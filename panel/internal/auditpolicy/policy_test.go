package auditpolicy

import "testing"

func TestDefaultPolicy(t *testing.T) {
 p := Default()
 if p != (Policy{RetentionDays: 30, MaxMiB: 20, RotationMiB: 2}) || !p.Valid() {
  t.Fatalf("invalid default policy: %+v", p)
 }
}

func TestPolicyValidation(t *testing.T) {
 tests := []struct{
  name string
  policy Policy
  valid bool
 }{
  {"minimum", Policy{1, 4, 1}, true},
  {"maximum", Policy{365, MaxMiB, MaxMiB/2}, true},
  {"odd maximum", Policy{30, 5, 2}, true},
  {"zero retention", Policy{0, 20, 2}, false},
  {"negative retention", Policy{-1, 20, 2}, false},
  {"excessive retention", Policy{366, 20, 2}, false},
  {"too little storage", Policy{30, 3, 1}, false},
  {"too much storage", Policy{30, MaxMiB+1, 2}, false},
  {"zero rotation", Policy{30, 20, 0}, false},
  {"rotation over half", Policy{30, 5, 3}, false},
  {"negative rotation", Policy{30, 20, -1}, false},
 }
 for _, tt := range tests {
  t.Run(tt.name, func(t *testing.T) {
   if got := tt.policy.Valid(); got != tt.valid {
    t.Fatalf("Valid(%+v) = %v; want %v", tt.policy, got, tt.valid)
   }
  })
 }
}

func TestBudgetAllocation(t *testing.T) {
 const mib = int64(1024 * 1024)
 for size := 4; size <= MaxMiB; size++ {
  p := Policy{RetentionDays:30, MaxMiB:size, RotationMiB:1}
  root, panel := p.RootBudget(), p.PanelBudget()
  if root != int64(size)*mib/2 || panel != root || root+panel != int64(size)*mib {
   t.Fatalf("invalid budget for %d MiB: root=%d panel=%d", size, root, panel)
  }
 }
}
