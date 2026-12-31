package accounts

import "fmt"

// PolicyRevision is an optimistic concurrency token for non-secret fields.
// Session counters and device activity must not invalidate an open form.
func PolicyRevision(expiry string, limit int64, disabled bool) string {
	return fmt.Sprintf("%d:%t:%s", limit, disabled, expiry)
}
