package apisix

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func parseUpstreamNode(raw string) (string, error) {
	var parsed *url.URL
	var err error
	if strings.Contains(raw, "://") {
		parsed, err = url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("invalid APISIX_UPSTREAM_ADDR: %w", err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return "", fmt.Errorf("APISIX_UPSTREAM_ADDR must use http or https")
		}
	} else {
		parsed, err = url.Parse("//" + raw)
		if err != nil {
			return "", fmt.Errorf("invalid APISIX_UPSTREAM_ADDR: %w", err)
		}
	}

	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("APISIX_UPSTREAM_ADDR must contain only a host and port")
	}
	if parsed.Host == "" || parsed.User != nil {
		return "", fmt.Errorf("APISIX_UPSTREAM_ADDR must include a host and port")
	}
	host, portText, err := net.SplitHostPort(parsed.Host)
	if err != nil || host == "" {
		return "", fmt.Errorf("APISIX_UPSTREAM_ADDR must include a valid host and port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("APISIX_UPSTREAM_ADDR must include a valid port")
	}
	return net.JoinHostPort(host, portText), nil
}
