// Copyright 2026 Wayback Archiver. All rights reserved.
// Use of this source code is governed by the GNU GPL v3
// license that can be found in the LICENSE file.

package reduxer // import "github.com/wabarc/wayback/reduxer"

import (
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
)

// isBlockedIP reports whether ip is an internal or non-public address.
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
}

// isBlockedHost reports whether host resolves to any non-public address.
func isBlockedHost(ctx context.Context, host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return isBlockedIP(ip)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return true
	}
	for _, ip := range ips {
		if isBlockedIP(ip.IP) {
			return true
		}
	}
	return false
}

// publicOnlyTransport refuses requests, including redirect hops,
// whose target host is an internal or non-public address.
type publicOnlyTransport struct {
	next http.RoundTripper
}

func (t publicOnlyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
		return nil, fmt.Errorf("unsupported scheme")
	}
	if isBlockedHost(req.Context(), req.URL.Hostname()) {
		return nil, fmt.Errorf("request to internal or non-public address is blocked")
	}
	return t.next.RoundTrip(req)
}

// warcHasInternal reports whether a WARC file holds any record fetched
// from an internal or non-public address.
func warcHasInternal(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return true
		}
		defer gz.Close()
		r = gz
	}

	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "WARC-IP-Address:") {
			ip := net.ParseIP(strings.TrimSpace(strings.TrimPrefix(line, "WARC-IP-Address:")))
			if isBlockedIP(ip) {
				return true
			}
		}
		if err == io.EOF {
			return false
		}
		if err != nil {
			return true
		}
	}
}

func newPublicOnlyTransport() http.RoundTripper {
	return publicOnlyTransport{next: http.DefaultTransport}
}
