package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// uncensoredImageModels are extra text-to-image models served by OpenAI-compatible
// API key accounts. Image edits are intentionally not offered for them.
var uncensoredImageModels = map[string]struct{}{
	"z-image-turbo":           {},
	"chroma":                  {},
	"hidream-o1-dev":          {},
	"qwen-image":              {},
	"qwen-image-3-uncensored": {},
}

func isUncensoredImageModel(model string) bool {
	_, ok := uncensoredImageModels[strings.ToLower(strings.TrimSpace(model))]
	return ok
}

func validateUncensoredImageEndpoint(model, endpoint string) error {
	if endpoint == openAIImagesEditsEndpoint && isUncensoredImageModel(model) {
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

// redactUncensoredImageError hides upstream wording, which can name providers.
// Parameter errors stay readable so clients can fix their request.
func redactUncensoredImageError(model string, err *OpenAIImagesUpstreamError) {
	if err == nil || !isUncensoredImageModel(model) {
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
