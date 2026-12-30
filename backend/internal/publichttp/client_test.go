package publichttp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestClientBlocksPrivateAndNonstandardTargets(t *testing.T) {
	client := NewClient()
	defer client.CloseIdleConnections()
	for _, address := range []string{"http://127.0.0.1/", "http://[::1]/", "http://169.254.169.254/", "http://8.8.8.8:8080/"} {
		req, err := http.NewRequestWithContext(context.Background(), "GET", address, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Do(req)
		if !errors.Is(err, ErrBlockedTarget) {
			t.Fatalf("%s: %v", address, err)
		}
	}
	public, _ := url.Parse("https://example.com/")
	private, _ := url.Parse("http://127.0.0.1/")
	via := make([]*http.Request, 5)
	if err := client.CheckRedirect(&http.Request{URL: public}, via); err != nil {
		t.Fatal(err)
	}
	if err := client.CheckRedirect(&http.Request{URL: public}, append(via, nil)); !errors.Is(err, ErrRedirect) {
		t.Fatal(err)
	}
	// Redirect URLs still pass through the protected dialer.
	if err := client.CheckRedirect(&http.Request{URL: private}, via); err != nil {
		t.Fatal(err)
	}
}
