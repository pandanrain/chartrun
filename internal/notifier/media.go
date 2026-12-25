package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// UploadFeishuImage obtains a Feishu tenant_access_token and uploads a PNG image,
// returning the resulting image_key that can be embedded directly in an interactive card.
func UploadFeishuImage(ctx context.Context, client *http.Client, appID, appSecret string, pngBytes []byte) (string, error) {
	if strings.TrimSpace(appID) == "" || strings.TrimSpace(appSecret) == "" || len(pngBytes) == 0 {
		return "", fmt.Errorf("feishu image upload requires app_id, app_secret, and image bytes")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	// 1. Obtain tenant_access_token
	tokenBody, _ := json.Marshal(map[string]string{
		"app_id":     appID,
		"app_secret": appSecret,
	})
	tokReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://open.feishu.cn/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(tokenBody))
	if err != nil {
		return "", err
	}
	tokReq.Header.Set("Content-Type", "application/json")
	tokResp, err := client.Do(tokReq)
	if err != nil {
		return "", fmt.Errorf("feishu token request failed: %w", err)
	}
	defer tokResp.Body.Close()

	var tokParsed struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := json.NewDecoder(tokResp.Body).Decode(&tokParsed); err != nil {
		return "", fmt.Errorf("decode feishu token response: %w", err)
	}
	if tokParsed.Code != 0 || tokParsed.TenantAccessToken == "" {
		return "", fmt.Errorf("feishu token error (%d): %s", tokParsed.Code, tokParsed.Msg)
	}

	// 2. Multipart upload to /open-apis/im/v1/images
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	_ = mw.WriteField("image_type", "message")
	fw, err := mw.CreateFormFile("image", "chart.png")
	if err != nil {
		return "", err
	}
	_, _ = fw.Write(pngBytes)
	_ = mw.Close()

	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://open.feishu.cn/open-apis/im/v1/images", &form)
	if err != nil {
		return "", err
	}
	upReq.Header.Set("Authorization", "Bearer "+tokParsed.TenantAccessToken)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())

	upResp, err := client.Do(upReq)
	if err != nil {
		return "", fmt.Errorf("feishu image upload failed: %w", err)
	}
	defer upResp.Body.Close()

	var upParsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			ImageKey string `json:"image_key"`
		} `json:"data"`
	}
	if err := json.NewDecoder(upResp.Body).Decode(&upParsed); err != nil {
		return "", fmt.Errorf("decode feishu upload response: %w", err)
	}
	if upParsed.Code != 0 || upParsed.Data.ImageKey == "" {
		return "", fmt.Errorf("feishu image upload error (%d): %s", upParsed.Code, upParsed.Msg)
	}
	return upParsed.Data.ImageKey, nil
}

// UploadSlackFile uploads a PNG or PDF report directly into a Slack channel using Slack's
// external upload v2 API (files.getUploadURLExternal -> PUT/POST bytes -> files.completeUploadExternal).
func UploadSlackFile(ctx context.Context, client *http.Client, botToken, channelID, filename string, data []byte, comment string) error {
	if strings.TrimSpace(botToken) == "" || strings.TrimSpace(channelID) == "" || len(data) == 0 {
		return fmt.Errorf("slack file upload requires bot_token, channel_id, and data")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	if filename == "" {
		filename = "chart.png"
	}

	// 1. Get upload URL
	vals := url.Values{}
	vals.Set("filename", filename)
	vals.Set("length", fmt.Sprintf("%d", len(data)))
	req1, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/files.getUploadURLExternal", strings.NewReader(vals.Encode()))
	if err != nil {
		return err
	}
	req1.Header.Set("Authorization", "Bearer "+botToken)
	req1.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp1, err := client.Do(req1)
	if err != nil {
		return fmt.Errorf("slack getUploadURLExternal failed: %w", err)
	}
	defer resp1.Body.Close()

	var parsed1 struct {
		OK        bool   `json:"ok"`
		Error     string `json:"error"`
		UploadURL string `json:"upload_url"`
		FileID    string `json:"file_id"`
	}
	if err := json.NewDecoder(resp1.Body).Decode(&parsed1); err != nil {
		return err
	}
	if !parsed1.OK || parsed1.UploadURL == "" || parsed1.FileID == "" {
		return fmt.Errorf("slack getUploadURLExternal error: %s", parsed1.Error)
	}

	// 2. Upload file bytes
	req2, err := http.NewRequestWithContext(ctx, http.MethodPost, parsed1.UploadURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req2.Header.Set("Content-Type", "application/octet-stream")
	resp2, err := client.Do(req2)
	if err != nil {
		return fmt.Errorf("slack binary upload failed: %w", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode < 200 || resp2.StatusCode >= 300 {
		return fmt.Errorf("slack binary upload returned HTTP %d", resp2.StatusCode)
	}

	// 3. Complete upload and share to channel
	completePayload, _ := json.Marshal(map[string]any{
		"files":           []map[string]string{{"id": parsed1.FileID, "title": filename}},
		"channel_id":      channelID,
		"initial_comment": comment,
	})
	req3, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/files.completeUploadExternal", bytes.NewReader(completePayload))
	if err != nil {
		return err
	}
	req3.Header.Set("Authorization", "Bearer "+botToken)
	req3.Header.Set("Content-Type", "application/json")
	resp3, err := client.Do(req3)
	if err != nil {
		return fmt.Errorf("slack completeUploadExternal failed: %w", err)
	}
	defer resp3.Body.Close()

	var parsed3 struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp3.Body).Decode(&parsed3); err != nil {
		return err
	}
	if !parsed3.OK {
		return fmt.Errorf("slack completeUploadExternal error: %s", parsed3.Error)
	}
	return nil
}
