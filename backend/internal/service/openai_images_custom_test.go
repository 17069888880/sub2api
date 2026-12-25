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

func customImageTestGroup() *Group {
	price := func(v float64) *float64 { return &v }
	return &Group{ID: 11, Platform: PlatformOpenAI, AllowImageGeneration: true, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
		{Platform: PlatformOpenAI, Models: []string{"z-image-turbo"}, BillingMode: BillingModeImage, PerRequestPrice: price(0.15)},
		{Platform: PlatformOpenAI, Models: []string{"per-request-image"}, BillingMode: BillingModePerRequest, PerRequestPrice: price(0.2)},
		{Platform: PlatformOpenAI, Models: []string{"free-image"}, BillingMode: BillingModeImage, PerRequestPrice: price(0)},
		{Platform: PlatformOpenAI, Models: []string{"tier-only-image"}, BillingMode: BillingModeImage, Intervals: []PricingInterval{{TierLabel: "1K", PerRequestPrice: price(0.1)}}},
		{Platform: PlatformOpenAI, Models: []string{"token-model"}, BillingMode: BillingModeToken, InputPrice: price(0.000001)},
	}}
}

func customImageContext(endpoint string, body []byte, group *Group) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if group != nil {
		c.Set("api_key", &APIKey{ID: 1, GroupID: &group.ID, Group: group})
	}
	return c, rec
}

func forwardCustomImage(t *testing.T, model string, mapping map[string]any, status int, response string) (*httptest.ResponseRecorder, *httpUpstreamRecorder, *OpenAIForwardResult, error) {
	t.Helper()
	body := []byte(fmt.Sprintf(`{"model":%q,"prompt":"a red fox","size":"1024x1024"}`, model))
	c, rec := customImageContext(openAIImagesGenerationsEndpoint, body, customImageTestGroup())
	upstream := &httpUpstreamRecorder{resp: &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}, "X-Ou-Provider": {"provider-a"}},
		Body:       io.NopCloser(strings.NewReader(response)),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	parsed, err := svc.ParseOpenAIImagesRequest(c, body)
	require.NoError(t, err)
	require.Equal(t, OpenAIImagesCapabilityAPIKey, parsed.RequiredCapability)
	credentials := map[string]any{"api_key": "image-key", "base_url": "https://compatible.example/v1", "pool_mode": true}
	if mapping != nil {
		credentials["model_mapping"] = mapping
	}
	result, err := svc.ForwardImages(context.Background(), c, &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: credentials}, body, parsed, "")
	return rec, upstream, result, err
}

func TestCustomImageModelsForward(t *testing.T) {
	const response = `{"created":1,"data":[{"b64_json":"aW1hZ2U="}],"usage":{"cost":0.01},"ou":{"provider":"provider-a"}}`
	for _, tt := range []struct {
		model, upstream string
		mapping         map[string]any
	}{
		{model: "z-image-turbo", upstream: "z-image-turbo"},
		{model: "per-request-image", upstream: "per-request-image"},
		{model: "z-image-turbo", upstream: "vendor/z-image", mapping: map[string]any{"z-image-turbo": "vendor/z-image"}},
	} {
		t.Run(tt.model+"_"+tt.upstream, func(t *testing.T) {
			rec, upstream, result, err := forwardCustomImage(t, tt.model, tt.mapping, http.StatusOK, response)
			require.NoError(t, err)
			require.Equal(t, 1, result.ImageCount)
			require.Equal(t, tt.model, result.Model, "billing must use the priced public name")
			require.Equal(t, "https://compatible.example/v1/images/generations", upstream.lastReq.URL.String())
			require.Equal(t, tt.upstream, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, "aW1hZ2U=", gjson.Get(rec.Body.String(), "data.0.b64_json").String())
			require.NotContains(t, rec.Body.String(), "provider-a")
			require.False(t, gjson.Get(rec.Body.String(), "usage.cost").Exists())
			require.Empty(t, rec.Header().Get("X-OU-Provider"))
		})
	}
}

func TestCustomImageModelBilledAtGroupPrice(t *testing.T) {
	group := customImageTestGroup()
	billing := &BillingService{cfg: &config.Config{}, fallbackPrices: map[string]*ModelPricing{}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, billingService: billing, resolver: NewModelPricingResolver(nil, billing)}
	for _, size := range []string{ImageBillingSize1K, ImageBillingSize2K, ImageBillingSize4K} {
		cost := svc.calculateOpenAIImageCost(context.Background(), "z-image-turbo", &APIKey{ID: 1, GroupID: &group.ID, Group: group},
			&OpenAIForwardResult{Model: "z-image-turbo", ImageCount: 2, ImageSize: size, ImageEndpoint: true}, 1)
		require.InDelta(t, 0.30, cost.ActualCost, 1e-9, size)
	}
}

func TestImagesRejectModelsWithoutPerImagePrice(t *testing.T) {
	for _, model := range []string{"unpriced-image", "free-image", "tier-only-image", "token-model"} {
		t.Run(model, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"model":%q,"prompt":"draw"}`, model))
			c, _ := customImageContext(openAIImagesGenerationsEndpoint, body, customImageTestGroup())
			_, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, body)
			require.ErrorContains(t, err, "images endpoint requires an image model")
		})
	}
	body := []byte(`{"model":"z-image-turbo","prompt":"draw"}`)
	c, _ := customImageContext(openAIImagesGenerationsEndpoint, body, nil)
	_, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, body)
	require.ErrorContains(t, err, "images endpoint requires an image model")
}

func TestCustomImageModelsRejectEdits(t *testing.T) {
	body := []byte(`{"model":"z-image-turbo","prompt":"draw","images":[{"image_url":"https://source.example/a.png"}]}`)
	c, _ := customImageContext(openAIImagesEditsEndpoint, body, customImageTestGroup())
	_, err := (&OpenAIGatewayService{}).ParseOpenAIImagesRequest(c, body)
	require.ErrorContains(t, err, "does not support image edits")
}

func TestCustomImageModelsHideProviderErrors(t *testing.T) {
	rec, _, _, err := forwardCustomImage(t, "z-image-turbo", map[string]any{"z-image-turbo": "vendor/z-image"}, http.StatusBadRequest,
		`{"error":{"message":"provider-a rejected the prompt","type":"upstream_error","code":"upstream_rejected_request"}}`)
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.NotContains(t, rec.Body.String(), "provider-a")
	require.NotContains(t, rec.Body.String(), "upstream")

	rec, _, _, err = forwardCustomImage(t, "z-image-turbo", nil, http.StatusBadRequest,
		`{"error":{"message":"size must be one of 1024x1024","type":"invalid_request_error","code":"invalid_size"}}`)
	require.Error(t, err)
	require.Contains(t, rec.Body.String(), "size must be one of")
}

func TestStripImageRouterMetadataKeepsOrdinaryResponses(t *testing.T) {
	body := []byte(`{"data":[{"b64_json":"aW1hZ2U="}],"usage":{"cost":1}}`)
	require.Equal(t, body, stripImageRouterMetadata(body))
}
