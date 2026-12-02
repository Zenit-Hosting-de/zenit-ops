package gitforge

import (
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const forgeMaxRedirects = 10

type transportPool struct {
	mu       sync.Mutex
	secure   *http.Transport
	insecure *http.Transport
}

var sharedTransports transportPool

func getSharedTransport(insecureSkipVerify bool) *http.Transport {
	sharedTransports.mu.Lock()
	defer sharedTransports.mu.Unlock()

	if insecureSkipVerify {
		if sharedTransports.insecure == nil {
			tr := cloneDefaultTransport()
			if tr.TLSClientConfig == nil {
				tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicitly requested for self-hosted instances
			} else {
				tr.TLSClientConfig = tr.TLSClientConfig.Clone()
				tr.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // explicitly requested for self-hosted instances
			}
			sharedTransports.insecure = tr
		}
		return sharedTransports.insecure
	}

	if sharedTransports.secure == nil {
		sharedTransports.secure = cloneDefaultTransport()
	}
	return sharedTransports.secure
}

func cloneDefaultTransport() *http.Transport {
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		return base.Clone()
	}
	return &http.Transport{}
}

// newHardenedHTTPClient constructs an *http.Client backed by a shared pooled *http.Transport
// and a CheckRedirect policy that caps redirects and strips sensitive auth headers whenever
// a redirect crosses hosts or changes scheme.
func newHardenedHTTPClient(timeout time.Duration, insecureSkipVerify bool, stripAcceptOnCrossHost bool) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: getSharedTransport(insecureSkipVerify),
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= forgeMaxRedirects {
				return errors.New("stopped after 10 redirects")
			}
			if len(via) > 0 {
				orig := via[0].URL
				if !strings.EqualFold(nextReq.URL.Host, orig.Host) || !strings.EqualFold(nextReq.URL.Scheme, orig.Scheme) {
					nextReq.Header.Del("Authorization")
					nextReq.Header.Del("PRIVATE-TOKEN")
					nextReq.Header.Del("X-GitHub-Api-Version")
					nextReq.Header.Del("Cookie")
					if stripAcceptOnCrossHost {
						nextReq.Header.Del("Accept")
					}
				}
			}
			return nil
		},
	}
}
