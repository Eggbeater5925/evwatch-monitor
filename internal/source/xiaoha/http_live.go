package xiaoha

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

var hbHTTPClient = &http.Client{
	Timeout: 25 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	},
}

func newJSONRequest(ctx context.Context, url string, body []byte) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
}

func doHTTP(req *http.Request) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			if req.Context().Err() != nil || req.GetBody == nil {
				break
			}
			rc, err := req.GetBody()
			if err != nil {
				break
			}
			req.Body = rc
			select {
			case <-time.After(300 * time.Millisecond):
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		}
		resp, err := hbHTTPClient.Do(req)
		if err != nil {
			var ne net.Error
			if attempt == 0 && req.Context().Err() == nil && (errors.As(err, &ne) || errors.Is(err, io.EOF)) {
				continue
			}
			return nil, err
		}
		if resp.StatusCode >= 400 {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		b, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		return b, readErr
	}
	return nil, fmt.Errorf("xiaoha http request failed")
}
