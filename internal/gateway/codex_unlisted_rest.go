package gateway

import (
	"bytes"
	"net/http"
	"time"
)

// When no account lists a model, AccountsFor still tries them all: a
// list can be stale. A 400 naming that same model confirms the omission
// for this account (#6317). Leave its other models and accounts alone.
func (c candidate) codexUnlisted(status int, body []byte) bool {
	a := c.p.Account
	if status != http.StatusBadRequest || a == nil || a.Agent != "codex" || a.User == "" || c.p.IsPlugin() || c.model == "" {
		return false
	}
	own := c.p.OwnModelID(c.model)
	return bytes.Contains(wordsOf(body), []byte("'"+own+"' model is not supported when using Codex with a ChatGPT account")) && !a.Lists(own)
}

// A refreshed list can bring the model back before the next probe.
// Read it outside the lock and never lift a rest that replaced this one.
func (c candidate) codexListedAgain(r Rest) (Rest, bool) {
	if c.p.Account == nil || !c.p.Account.Lists(c.p.OwnModelID(c.model)) {
		return r, true
	}
	restingUntil.Lock()
	if restingUntil.note[r.Key].codexUnlisted && restingUntil.m[r.Key].Equal(r.Until) {
		delete(restingUntil.m, r.Key)
		delete(restingUntil.note, r.Key)
		delete(restingUntil.askedResting, r.Key)
		liftedLocked(r.Key, time.Now())
	}
	restingUntil.Unlock()
	saveDropped()
	return restOf(r.Key)
}
