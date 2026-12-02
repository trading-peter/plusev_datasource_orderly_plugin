//go:build wasip1

package orderly

import (
	"crypto/ed25519"
	"encoding/json"
	"testing"

	rt "github.com/plusev-terminal/go-plugin-common/v2/requester/types"

	"github.com/trading-peter/plusev_datasource_orderly_plugin/urls"
)

// recordingRequester is an rt.RequestDoer fake shaped like the plugin-common
// mock requester: it answers every call with one canned success payload and
// records the requests (the mock only keeps the URLs; the headers are needed
// here).
type recordingRequester struct {
	response string
	requests []*rt.Request
}

func (r *recordingRequester) Send(req *rt.Request, response any) (*rt.Response, error) {
	r.requests = append(r.requests, req)

	if err := json.Unmarshal([]byte(r.response), response); err != nil {
		return nil, err
	}

	return &rt.Response{Status: 200, Body: []byte(r.response)}, nil
}

// newAuthenticatedClient builds a client over the recorder with credentials,
// so addAuthHeaders signs every request it sends.
func newAuthenticatedClient(recorder *recordingRequester) *Client {
	c := NewClient(recorder, urls.DefaultBaseURL, urls.DefaultWSBaseURL, false)
	c.accountID = "account"
	c.apiKey = "ed25519:key"
	c.secretKey = ed25519.NewKeyFromSeed([]byte("0123456789abcdef0123456789abcdef"))

	return c
}

// Orderly refuses the wrong content type with code -1005 (observed on every
// cancel that sent JSON, and on a bodiless DELETE that sent none), so the
// authenticated header pass derives Content-Type from the body: a signed
// JSON body goes out as application/json, bodiless reads and cancels as
// application/x-www-form-urlencoded.
func TestAuthHeadersContentTypeFollowsBody(t *testing.T) {
	tests := []struct {
		name    string
		call    func(c *Client) error
		method  string
		hasBody bool
	}{
		{"cancel order", func(c *Client) error {
			_, err := c.CancelOrder("1", "PERP_BTC_USDC")
			return err
		}, "DELETE", false},
		{"cancel order by client order id", func(c *Client) error {
			_, err := c.CancelOrderByClientID("c1", "PERP_BTC_USDC")
			return err
		}, "DELETE", false},
		{"cancel algo order", func(c *Client) error {
			_, err := c.CancelAlgoOrder("1", "PERP_BTC_USDC")
			return err
		}, "DELETE", false},
		{"cancel algo order by client order id", func(c *Client) error {
			_, err := c.CancelAlgoOrderByClientID("c1", "PERP_BTC_USDC")
			return err
		}, "DELETE", false},
		{"cancel all pending orders", func(c *Client) error {
			_, err := c.CancelAllPendingOrders("")
			return err
		}, "DELETE", false},
		{"cancel all pending algo orders", func(c *Client) error {
			_, err := c.CancelAllPendingAlgoOrders("")
			return err
		}, "DELETE", false},
		{"get orders", func(c *Client) error {
			_, err := c.GetOrders(true)
			return err
		}, "GET", false},
		{"create order", func(c *Client) error {
			_, err := c.CreateOrder(CreateOrderRequest{Symbol: "PERP_BTC_USDC", OrderType: "LIMIT", Side: "BUY"})
			return err
		}, "POST", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := &recordingRequester{response: `{"success":true}`}
			c := newAuthenticatedClient(recorder)

			if err := tt.call(c); err != nil {
				t.Fatalf("call failed: %v", err)
			}

			if len(recorder.requests) != 1 {
				t.Fatalf("expected exactly one request, got %d", len(recorder.requests))
			}

			req := recorder.requests[0]
			if req.Method != tt.method {
				t.Errorf("method = %s, want %s", req.Method, tt.method)
			}

			if bool(len(req.Body) > 0) != tt.hasBody {
				t.Errorf("request has body %v, want %v", len(req.Body) > 0, tt.hasBody)
			}

			// Only the authenticated pass normalises the content type, so
			// the request must have gone through it.
			if _, signed := req.Headers["orderly-signature"]; !signed {
				t.Fatal("request is not signed: the authenticated header pass did not run")
			}

			wantContentType := "application/x-www-form-urlencoded"
			if tt.hasBody {
				wantContentType = "application/json"
			}

			if got := req.Headers["Content-Type"]; got != wantContentType {
				t.Errorf("Content-Type = %q, want %q", got, wantContentType)
			}
		})
	}
}
