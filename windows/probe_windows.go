//go:build windows

package main

import (
	"net"
	"net/http"
	"time"
)

var probeClient = &http.Client{Timeout: 1200 * time.Millisecond, Transport: &http.Transport{
	Proxy: nil, DisableKeepAlives: true,
	DialContext: (&net.Dialer{Timeout: 800 * time.Millisecond}).DialContext,
}}
