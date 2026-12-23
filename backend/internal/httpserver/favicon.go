package httpserver

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"apptime/backend/internal/httpresponse"
	"golang.org/x/net/html"
)

const faviconLimit = 256 * 1024

var faviconSlots = make(chan struct{}, 10)

type faviconWindow struct {
	start time.Time
	count int
}

var faviconRequests = struct {
	sync.Mutex
	windows map[int64]faviconWindow
}{windows: map[int64]faviconWindow{}}

func allowFaviconRequest(userID int64, now time.Time) bool {
	faviconRequests.Lock()
	defer faviconRequests.Unlock()
	window, exists := faviconRequests.windows[userID]
	if !exists || now.Sub(window.start) >= time.Minute {
		if len(faviconRequests.windows) >= 10000 {
			for id, item := range faviconRequests.windows {
				if now.Sub(item.start) >= time.Minute {
					delete(faviconRequests.windows, id)
				}
			}
			if len(faviconRequests.windows) >= 10000 {
				return false
			}
		}
		window = faviconWindow{start: now}
	}
	if window.count >= 240 {
		return false
	}
	window.count++
	faviconRequests.windows[userID] = window
	return true
}

var forbiddenNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range forbiddenNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func faviconClient() *http.Client {
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || (port != "80" && port != "443") {
				return nil, errors.New("unsupported address")
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			dialer := net.Dialer{}
			for _, ip := range addresses {
				if !publicAddress(ip) {
					continue
				}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
			}
			return nil, errors.New("no reachable public address")
		},
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !validFaviconURL(req.URL) {
				return errors.New("invalid redirect")
			}
			return nil
		},
	}
}

func validFaviconURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func faviconResponse(ctx context.Context, client *http.Client, address string, limit int64, truncate bool) ([]byte, *url.URL) {
	u, err := url.Parse(address)
	if err != nil || !validFaviconURL(u) {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil
	}
	if int64(len(data)) > limit {
		if !truncate {
			return nil, nil
		}
		data = data[:limit]
	}
	return data, resp.Request.URL
}

func findFavicon(ctx context.Context, client *http.Client, address string) []byte {
	page, base := faviconResponse(ctx, client, address, 1024*1024, true)
	if base == nil {
		base, _ = url.Parse(address)
	}
	if !validFaviconURL(base) {
		return nil
	}
	candidates := []string{}
	tokenizer := html.NewTokenizer(bytes.NewReader(page))
	for len(candidates) < 5 {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := tokenizer.Token()
		if token.Data != "link" {
			continue
		}
		var rel, href string
		for _, attr := range token.Attr {
			switch attr.Key {
			case "rel":
				rel = attr.Val
			case "href":
				href = attr.Val
			}
		}
		for _, word := range strings.Fields(strings.ToLower(rel)) {
			if (word == "icon" || word == "apple-touch-icon") && href != "" {
				if link, err := base.Parse(href); err == nil && validFaviconURL(link) {
					candidates = append(candidates, link.String())
				}
				break
			}
		}
	}
	candidates = append(candidates, base.ResolveReference(&url.URL{Path: "/favicon.png"}).String())
	candidates = append(candidates, base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String())
	for _, candidate := range candidates {
		data, _ := faviconResponse(ctx, client, candidate, faviconLimit, false)
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err == nil && config.Width > 0 && config.Width <= 1024 && config.Height > 0 && config.Height <= 1024 {
			if _, err := png.Decode(bytes.NewReader(data)); err == nil {
				return data
			}
		}
	}
	return nil
}

type faviconRequest struct {
	URL string `json:"url" binding:"required"`
}

// @Summary Fetch a monitor favicon
// @Description Finds a PNG icon on a public HTTP(S) site. Private addresses and nonstandard ports are blocked. Limit: 240 requests per user per minute per server.
// @Tags monitors
// @Accept json
// @Produce image/png,json
// @Security BearerAuth
// @Param request body faviconRequest true "Site URL"
// @Success 200 {file} file "PNG favicon"
// @Success 204 "No PNG favicon available"
// @Failure 400,401,403,415,429,500 {object} httpresponse.ErrorResponse
// @Header 429 {string} Retry-After "Seconds until retry"
// @Router /monitors/favicon [post]
func monitorFavicon(service authService) http.HandlerFunc {
	client := faviconClient()
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := monitorUser(w, r, service)
		if !ok {
			return
		}
		if !allowFaviconRequest(userID, time.Now()) {
			w.Header().Set("Retry-After", "60")
			httpresponse.Error(w, http.StatusTooManyRequests, "favicon request rate exceeded")
			return
		}
		var request faviconRequest
		if !httpresponse.Decode(w, r, &request) {
			return
		}
		address := strings.TrimSpace(request.URL)
		u, err := url.Parse(address)
		if err != nil || len(address) > 2048 || !validFaviconURL(u) {
			httpresponse.Error(w, http.StatusBadRequest, "invalid input")
			return
		}
		// Query strings may contain secrets and are not needed to discover a site's icon.
		u.RawQuery, u.Fragment = "", ""
		queueCtx, cancelQueue := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancelQueue()
		select {
		case faviconSlots <- struct{}{}:
			defer func() { <-faviconSlots }()
		case <-queueCtx.Done():
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		data := findFavicon(ctx, client, u.String())
		if len(data) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	}
}
