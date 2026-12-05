package external

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	"reconcile/internal/domain"
)

// HTTPCallbackHandler 把回包 POST 到本地服务的内部端点；
// 端点不可用时返回错误，mock 侧仍保留回包事件供对账补偿。
func HTTPCallbackHandler(endpoint string) CallbackHandler {
	client := &http.Client{Timeout: 5 * time.Second}
	return func(event domain.CallbackEvent) {
		body, err := json.Marshal(event)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		_ = resp.Body.Close()
	}
}
