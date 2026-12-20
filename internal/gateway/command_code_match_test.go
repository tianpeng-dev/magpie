package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

func TestCommandCodeRejectionScope(t *testing.T) {
	p := provider.Provider{ID: provider.CommandCodePlanID}
	if !bareCommandCodeRejection(p, 400, []byte(ccGroupRefusal)) {
		t.Fatal("missed the subscription")
	}
	for _, body := range []string{
		`{"error":{"code":"context_length_exceeded","message":"The provider rejected this request (type: invalid_request_error)."}}`,
		`{"error":{"message":"The provider rejected this request (type: invalid_request_error, param: input)."}}`,
		`{"error":{"message":"Quoted: The provider rejected this request (type: invalid_request_error)."}}`,
		`{"error":{"message":"Invalid request"}}`,
	} {
		if bareCommandCodeRejection(p, 400, []byte(body)) {
			t.Errorf("misclassified %s", body)
		}
	}
	if bareCommandCodeRejection(p, 422, []byte(ccGroupRefusal)) {
		t.Error("accepted a different status")
	}
	h := newHoldWriter(httptest.NewRecorder(), true)
	h.WriteHeader(http.StatusOK)
	if h.mayAskAgain() {
		t.Error("already sent a response")
	}
}
