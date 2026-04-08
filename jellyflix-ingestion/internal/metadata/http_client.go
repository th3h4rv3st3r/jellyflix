package metadata

import (
	"net"
	"net/http"
	"time"
)

var sharedTransport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          64,
	MaxIdleConnsPerHost:   16,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
}

var sharedTMDBHTTPClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: sharedTransport,
}

var sharedImageHTTPClient = &http.Client{
	Timeout:   60 * time.Second,
	Transport: sharedTransport,
}
