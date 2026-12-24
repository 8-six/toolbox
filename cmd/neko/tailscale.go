package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	tailscaleTimeout = 15 * time.Second

	// Tailscale accepts the traffic of the tailnet before ufw sees it only in this mode.
	netfilterOn = 2

	operatorHint = "pkexec tailscale set --operator=$USER"
)

var (
	errFunnel          = errors.New("port open to the internet through Tailscale Funnel")
	errHTTPSDisabled   = errors.New("HTTPS is off in the tailnet; turn it on at https://login.tailscale.com/admin/dns")
	errNotLocal        = errors.New("the Tailscale address is not on this computer")
	errNotConnected    = errors.New("not connected to a tailnet; run tailscale up")
	errNoAddress       = errors.New("no IPv4 address in the tailnet")
	errPortTaken       = errors.New("tailscale serve already uses this port")
	errTailscaleAccess = errors.New("no permission to change tailscale serve; run " + operatorHint)
)

// A servedPage is an address that `tailscale serve` leads to a port of this computer. An empty Host
// stands for any name of this computer.
type servedPage struct {
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Target string `json:"target"`
}

type tailnetNode struct {
	host    string
	address string
}

func findTailnetNode(ctx context.Context) (tailnetNode, error) {
	ctx, cancel := context.WithTimeout(ctx, tailscaleTimeout)
	defer cancel()

	output, err := commandOutput(ctx, "tailscale", "status", "--json")
	if err != nil {
		return tailnetNode{}, err
	}

	var status struct {
		BackendState string
		CertDomains  []string
		Self         struct {
			DNSName      string
			TailscaleIPs []netip.Addr
		}
	}

	err = json.Unmarshal(output, &status)
	if err != nil {
		return tailnetNode{}, fmt.Errorf("parse tailscale status: %w", err)
	}

	if status.BackendState != "Running" {
		return tailnetNode{}, errNotConnected
	}

	if len(status.CertDomains) == 0 {
		return tailnetNode{}, errHTTPSDisabled
	}

	for _, address := range status.Self.TailscaleIPs {
		if address.Is4() {
			err = checkLocalAddress(ctx, address.String())
			if err != nil {
				return tailnetNode{}, err
			}

			return tailnetNode{host: strings.TrimSuffix(status.Self.DNSName, "."), address: address.String()}, nil
		}
	}

	return tailnetNode{}, errNoAddress
}

// checkLocalAddress fails when Tailscale runs without a network interface, as in a container.
// Podman cannot publish the video there.
func checkLocalAddress(ctx context.Context, address string) error {
	var listen net.ListenConfig

	connection, err := listen.ListenPacket(ctx, "udp", net.JoinHostPort(address, "0"))
	if err != nil {
		return fmt.Errorf("%w: %w", errNotLocal, err)
	}

	return connection.Close()
}

type serveStatus struct {
	serveConfig

	// One entry for each `tailscale serve` that runs in a terminal.
	Foreground map[string]serveConfig
}

type serveConfig struct {
	TCP map[string]struct{ HTTPS bool }
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}
	AllowFunnel map[string]bool
}

func readServeStatus(ctx context.Context) (serveStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, tailscaleTimeout)
	defer cancel()

	output, err := commandOutput(ctx, "tailscale", "serve", "status", "--json")
	if err != nil {
		return serveStatus{}, err
	}

	var status serveStatus

	err = json.Unmarshal(output, &status)
	if err != nil {
		return serveStatus{}, fmt.Errorf("parse tailscale serve status: %w", err)
	}

	return status, nil
}

func (config serveConfig) leadsTo(page servedPage) bool {
	for address, site := range config.Web {
		host, port, err := net.SplitHostPort(address)
		if err != nil || port != strconv.Itoa(page.Port) || page.Host != "" && page.Host != host {
			continue
		}

		if site.Handlers["/"].Proxy == page.Target {
			return true
		}
	}

	return false
}

// checkPage accepts an address that is free or that already leads to this page or a previous one.
func (status serveStatus) checkPage(page servedPage, previous []servedPage) error {
	port := strconv.Itoa(page.Port)
	address := net.JoinHostPort(page.Host, port)
	taken := fmt.Errorf("%w: %d; choose another https_port", errPortTaken, page.Port)

	if status.AllowFunnel[address] {
		return fmt.Errorf("%w: %d", errFunnel, page.Port)
	}

	for _, session := range status.Foreground {
		if _, isUsed := session.TCP[port]; isUsed {
			return taken
		}
	}

	listener, isUsed := status.TCP[port]
	if !isUsed {
		return nil
	}

	if !listener.HTTPS {
		return taken
	}

	// The port can have other paths, or addresses from before this computer was renamed.
	if _, isRootUsed := status.Web[address].Handlers["/"]; !isRootUsed || status.leadsTo(page) {
		return nil
	}

	if slices.ContainsFunc(previous, status.leadsTo) {
		return nil
	}

	return taken
}

func serve(ctx context.Context, page servedPage) error {
	return changeServe(ctx, "serve", "--bg", "--yes", httpsFlag(page.Port), page.Target)
}

// releasePages returns the pages that are still served: the ones to keep, and the ones that failed.
func releasePages(
	ctx context.Context, pages []servedPage, isKept func(servedPage) bool,
) ([]servedPage, error) {
	var (
		remaining []servedPage
		failures  []error
	)

	for _, page := range pages {
		if isKept != nil && isKept(page) {
			remaining = append(remaining, page)

			continue
		}

		err := stopServing(ctx, page)
		if err != nil {
			remaining = append(remaining, page)
			failures = append(failures, err)
		}
	}

	return remaining, errors.Join(failures...)
}

// stopServing leaves the address alone when someone else has changed it since `neko up`.
func stopServing(ctx context.Context, page servedPage) error {
	status, err := readServeStatus(ctx)
	if errors.Is(err, errNotInstalled) {
		return nil
	}

	if err != nil || !status.leadsTo(page) {
		return err
	}

	err = changeServe(ctx, "serve", httpsFlag(page.Port), "--set-path=/", "off")
	if err != nil && strings.Contains(err.Error(), "handler does not exist") {
		// The computer has another name now, and nothing answers at the old one.
		return nil
	}

	return err
}

func changeServe(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, tailscaleTimeout)
	defer cancel()

	_, err := commandOutput(ctx, "tailscale", args...)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "denied") {
		return errTailscaleAccess
	}

	return err
}

func httpsFlag(port int) string {
	return "--https=" + strconv.Itoa(port)
}

type tailscalePreferences struct {
	OperatorUser  string
	NetfilterMode int
}

func readTailscalePreferences(ctx context.Context) (tailscalePreferences, error) {
	ctx, cancel := context.WithTimeout(ctx, tailscaleTimeout)
	defer cancel()

	output, err := commandOutput(ctx, "tailscale", "debug", "prefs")
	if err != nil {
		return tailscalePreferences{}, err
	}

	var preferences tailscalePreferences

	err = json.Unmarshal(output, &preferences)
	if err != nil {
		return tailscalePreferences{}, fmt.Errorf("parse tailscale debug prefs: %w", err)
	}

	return preferences, nil
}

func (preferences *tailscalePreferences) checkOperator() error {
	current, err := user.Current()
	if err != nil {
		return fmt.Errorf("find the current user: %w", err)
	}

	if current.Uid != "0" && current.Username != preferences.OperatorUser {
		return errTailscaleAccess
	}

	return nil
}
