package aa

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// DefaultUA matches the Chrome UA used by scripts/aa_recover_deprecated.py.
	DefaultUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// HTTPSGet fetches url with retries. It returns the body and final HTTP status;
// err is non-nil only for transport failures (non-2xx statuses are returned as
// status with a nil error so callers can distinguish 404 from network failure).
func HTTPSGet(url string, timeout time.Duration, attempts int) ([]byte, int, error) {
	if attempts < 1 {
		attempts = 1
	}
	client := &http.Client{Timeout: timeout}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("User-Agent", DefaultUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,*/*")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			time.Sleep(time.Duration(attempt+1) * 750 * time.Millisecond)
			continue
		}
		body, rerr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			time.Sleep(time.Duration(attempt+1) * 750 * time.Millisecond)
			continue
		}
		status := resp.StatusCode
		if status == http.StatusOK && len(body) > 0 {
			return body, status, nil
		}
		if status == http.StatusTooManyRequests || status >= 500 {
			lastErr = fmt.Errorf("GET %s: HTTP %d", url, status)
			time.Sleep(time.Duration(attempt+1) * time.Second)
			continue
		}
		// 4xx (including 404) is a definitive answer, not a transport failure.
		return body, status, nil
	}
	if lastErr == nil {
		lastErr = errors.New("request failed")
	}
	return nil, 0, lastErr
}
