package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const customImageRequestKey = "openai_custom_image_request"

// isCustomImageModel reports whether the group of the calling API key prices model
// per image. Such models are accepted on the images endpoint whatever their name is,
// so they can be added from the admin UI. A positive default price is required:
// size tiers alone could leave some sizes free.
func isCustomImageModel(c *gin.Context, model string) bool {
	if c == nil || strings.TrimSpace(model) == "" || isOpenAIImageGenerationModel(model) || isGeminiCompatibleImageModel(model) {
		return false
	}
	pricing := matchGroupModelPricing(apiKeyGroup(getAPIKeyFromContext(c)), model)
	if pricing == nil || (pricing.BillingMode != BillingModeImage && pricing.BillingMode != BillingModePerRequest) {
		return false
	}
	return pricing.PerRequestPrice != nil && *pricing.PerRequestPrice > 0
}

// validateImagesRequestModel accepts the built-in image models and the custom ones
// priced by the group. Custom models are text-to-image only.
func validateImagesRequestModel(c *gin.Context, model, endpoint string) error {
	if !isCustomImageModel(c, model) {
		return validateCompatibleImagesModel(model)
	}
	if endpoint == openAIImagesEditsEndpoint {
		return fmt.Errorf("model %q does not support image edits", strings.TrimSpace(model))
	}
	return nil
}

// stripImageRouterMetadata removes the upstream router's "ou" object, which names
// the provider that served the request, together with the upstream cost.
func stripImageRouterMetadata(body []byte) []byte {
	if !gjson.GetBytes(body, "ou").Exists() {
		return body
	}
	for _, path := range []string{"ou", "usage.cost"} {
		if next, err := sjson.DeleteBytes(body, path); err == nil {
			body = next
		}
	}
	return body
}

// redactCustomImageError hides upstream wording, which can name providers.
// Parameter errors stay readable so clients can fix their request.
func redactCustomImageError(c *gin.Context, err *OpenAIImagesUpstreamError) {
	if c == nil || err == nil || !c.GetBool(customImageRequestKey) {
		return
	}
	switch err.Code {
	case "invalid_size", "invalid_request", "prompt_too_long":
		return
	}
	err.Code = ""
	err.Param = ""
	if err.StatusCode >= http.StatusBadRequest && err.StatusCode < http.StatusInternalServerError {
		err.ErrorType = "invalid_request_error"
		err.Message = "The image request was rejected. Adjust the prompt or parameters and try again."
		return
	}
	err.ErrorType = "api_error"
	err.Message = "Image generation is temporarily unavailable, please retry later"
}
