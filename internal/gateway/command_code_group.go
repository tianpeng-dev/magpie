package gateway

import (
	"encoding/json"
	"net/http"

	"github.com/yetone/magpie/internal/provider"
)

// Read the vendor's exact message before the gateway adds its name (#9908).
// A refusal that names a field or an error code has its own meaning.
func bareCommandCodeRejection(p provider.Provider, status int, body []byte) bool {
	if status != http.StatusBadRequest || !commandCodeBackend(p) {
		return false
	}
	var e struct {
		Error struct {
			Message string
			Type    string
			Code    json.RawMessage
			Param   json.RawMessage
		}
	}
	return json.Unmarshal(body, &e) == nil &&
		e.Error.Message == "The provider rejected this request (type: invalid_request_error)." &&
		(e.Error.Type == "" || e.Error.Type == "invalid_request_error") &&
		len(e.Error.Code) == 0 && len(e.Error.Param) == 0
}

func commandCodeBackend(p provider.Provider) bool {
	return p.ID == provider.CommandCodePlanID || p.VendorPreset() == "commandcode" ||
		p.VendorHost() == "api.commandcode.ai"
}

// The planned group already accounts for the caller's permissions, model
// capabilities and ordering. Skip other accounts and aliases of this vendor.
func afterCommandCode(left []candidate, rejected candidate) (candidate, bool) {
	for _, next := range left {
		if next.p.ID != rejected.p.ID && !commandCodeBackend(next.p) {
			return next, true
		}
	}
	return candidate{}, false
}
