package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	tailscaleTimeout = 15 * time.Second

	operatorHint = "pkexec tailscale set --operator=$USER"
)

var (
	errFunnel          = errors.New("port open to the internet through Tailscale Funnel")
	errHTTPSDisabled   = errors.New("HTTPS is off in the tailnet; turn it on at https://login.tailscale.com/admin/dns")
	errNotConnected    = errors.New("not connected to a tailnet; run tailscale up")
	errNoAddress       = errors.New("no IPv4 address in the tailnet")
	errPortTaken       = errors.New("tailscale serve already uses this port")
	errTailscaleAccess = errors.New("no permission to change tailscale serve; run " + operatorHint)
)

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
			return tailnetNode{host: strings.TrimSuffix(status.Self.DNSName, "."), address: address.String()}, nil
		}
	}

	return tailnetNode{}, errNoAddress
}

type serveStatus struct {
	TCP map[string]json.RawMessage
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

// proxies reports whether the port has a single handler and it leads to target.
func (status serveStatus) proxies(port int, target string) bool {
	for address, site := range status.Web {
		if matchesPort(address, port) {
			return len(site.Handlers) == 1 && site.Handlers["/"].Proxy == target
		}
	}

	return false
}

// checkPort accepts a port that is free or that already leads to one of the targets.
func (status serveStatus) checkPort(port int, targets ...string) error {
	for address, isAllowed := range status.AllowFunnel {
		if isAllowed && matchesPort(address, port) {
			return fmt.Errorf("%w: %d", errFunnel, port)
		}
	}

	if _, isUsed := status.TCP[strconv.Itoa(port)]; !isUsed {
		return nil
	}

	for _, target := range targets {
		if status.proxies(port, target) {
			return nil
		}
	}

	return fmt.Errorf("%w: %d; choose another https_port", errPortTaken, port)
}

func matchesPort(address string, port int) bool {
	_, addressPort, err := net.SplitHostPort(address)

	return err == nil && addressPort == strconv.Itoa(port)
}

func serve(ctx context.Context, port int, target string) error {
	return changeServe(ctx, "serve", "--bg", "--yes", httpsFlag(port), target)
}

// stopServing leaves the port alone when someone else has changed it since `neko up`.
func stopServing(ctx context.Context, port int, target string) error {
	status, err := readServeStatus(ctx)
	if err != nil {
		return err
	}

	if !status.proxies(port, target) {
		return nil
	}

	return changeServe(ctx, "serve", httpsFlag(port), "off")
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
