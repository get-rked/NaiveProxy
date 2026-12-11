// Package auditpolicy defines the shared retention policy for all event sources.
package auditpolicy

const MaxMiB = 64
const MaxSegments = 32
type Policy struct {
 RetentionDays int `json:"retention_days"`
 MaxMiB int `json:"max_mib"`
 RotationMiB int `json:"rotation_mib"`
}
func Default() Policy { return Policy{30,20,2} }
func (p Policy) Valid() bool {
 return p.RetentionDays >= 1 && p.RetentionDays <= 365 && p.MaxMiB >= 4 && p.MaxMiB <= MaxMiB && p.RotationMiB >= 1 && p.RotationMiB <= p.MaxMiB/2
}
func (p Policy) RootBudget() int64 { return int64(p.MaxMiB)*1024*1024/2 }
func (p Policy) PanelBudget() int64 { return int64(p.MaxMiB)*1024*1024-p.RootBudget() }
