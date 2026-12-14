package gateway

import "time"

// QueueWaits splits one try's Queued milliseconds without naming any keys.
type QueueWaits struct {
	Key      int64 `json:"key,omitempty"`
	Issuer   int64 `json:"issuer,omitempty"`
	Provider int64 `json:"provider,omitempty"`
	RPM      int64 `json:"rpm,omitempty"`
}

// queueWaits reads the same waits as Queued. The key wait includes the
// issuer. Round cumulative times so the parts add up even across short
// waits, and leave an unqueued try as small as before.
func queueWaits(key, issuer, lane, minute time.Duration) *QueueWaits {
	total := (key + lane + minute).Milliseconds()
	if total == 0 {
		return nil
	}
	own := (key - issuer).Milliseconds()
	keys := key.Milliseconds()
	slots := (key + lane).Milliseconds()
	return &QueueWaits{Key: own, Issuer: keys - own, Provider: slots - keys, RPM: total - slots}
}
