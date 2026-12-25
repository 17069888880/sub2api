//go:build unit

package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func forwardUncensoredImage(t *testing.T, model string, status int, response string) (*httptest.ResponseRecorder, *httpUpstreamRecorder, *OpenAIForwardResult, error) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	body := []byte(fmt.Sprintf(`{"model":%q,"prompt":"a red fox","size":"1024x1024"}`, model))
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, openAIImagesGenerationsEndpoint, bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}, "X-Ou-Provider": {"venice"}},
		Body:       io.NopCloser(strings.NewReader(response)),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	parsed, err := svc.ParseOpenAIImagesRequest(c, body)
	require.NoError(t, err)
	require.Equal(t, OpenAIImagesCapabilityAPIKey, parsed.RequiredCapability)
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"api_key": "image-key", "base_url": "https://compatible.example/v1", "pool_mode": true,
	}}
	result, err := svc.ForwardImages(context.Background(), c, account, body, parsed, "")
	return rec, upstream, result, err
}

func TestUncensoredImagesForward(t *testing.T) {
	for model := range uncensoredImageModels {
		t.Run(model, func(t *testing.T) {
			rec, upstream, result, err := forwardUncensoredImage(t, model, http.StatusOK,
				`{"created":1,"data":[{"b64_json":"aW1hZ2U="}],"usage":{"cost":0.01},"ou":{"provider":"venice"}}`)
			require.NoError(t, err)
			require.Equal(t, 1, result.ImageCount)
			require.Equal(t, "https://compatible.example/v1/images/generations", upstream.lastReq.URL.String())
			require.Equal(t, model, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, "aW1hZ2U=", gjson.Get(rec.Body.String(), "data.0.b64_json").String())
			require.False(t, gjson.Get(rec.Body.String(), "ou").Exists())
			require.False(t, gjson.Get(rec.Body.String(), "usage.cost").Exists())
			require.Empty(t, rec.Header().Get("X-OU-Provider"))
			require.False(t, isOpenAIImageGenerationModel(model))
		})
	}
}

func TestUncensoredImagesRejectEdits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"model":"z-image-turbo","prompt":"draw","images":[{"image_url":"https://source.example/a.png"}]}`)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, openAIImagesEditsEndpoint, bytes.NewReader(body))
	_, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, body)
	require.ErrorContains(t, err, "does not support image edits")
}

func TestUncensoredImagesHideProviderErrors(t *testing.T) {
	rec, _, _, err := forwardUncensoredImage(t, "chroma", http.StatusBadRequest,
		`{"error":{"message":"venice rejected the prompt","type":"upstream_error","code":"upstream_rejected_request"}}`)
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.NotContains(t, rec.Body.String(), "venice")
	require.NotContains(t, rec.Body.String(), "upstream")

	rec, _, _, err = forwardUncensoredImage(t, "chroma", http.StatusBadRequest,
		`{"error":{"message":"size must be one of 1024x1024","type":"invalid_request_error","code":"invalid_size"}}`)
	require.Error(t, err)
	require.Contains(t, rec.Body.String(), "size must be one of")
}

func TestStripImageRouterMetadataKeepsOrdinaryResponses(t *testing.T) {
	body := []byte(`{"data":[{"b64_json":"aW1hZ2U="}],"usage":{"cost":1}}`)
	require.Equal(t, body, stripImageRouterMetadata(body))
}
