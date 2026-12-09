package main

import (
 "testing"
 "time"
)

func TestMetricHistoryRetainsOnlyRollingFiveMinutes(t *testing.T) {
 now:=time.Date(2026,12,9,12,0,0,0,time.UTC)
 history:=[]metricSample{
  {SampledAt:now.Add(-6*time.Minute)},
  {SampledAt:now.Add(-5*time.Minute-time.Second)},
  {SampledAt:now.Add(-4*time.Minute)},
 }
 history=trimMetricHistory(history,metricSample{SampledAt:now})
 if len(history)!=2 { t.Fatalf("history length = %d, want 2",len(history)) }
 if !history[0].SampledAt.Equal(now.Add(-4*time.Minute)) { t.Fatalf("oldest retained sample = %s",history[0].SampledAt) }
 if !history[len(history)-1].SampledAt.Equal(now) { t.Fatal("latest sample was not retained") }
}

func TestMetricHistoryRetainsBoundarySample(t *testing.T) {
 now:=time.Now().UTC()
 boundary:=now.Add(-metricHistoryWindow)
 history:=trimMetricHistory(nil,metricSample{SampledAt:boundary})
 history=trimMetricHistory(history,metricSample{SampledAt:now})
 if len(history)!=2 { t.Fatalf("history length = %d, want boundary and current samples",len(history)) }
}

func TestMetricPercentHandlesEmptyTotals(t *testing.T) {
 if got:=metricPercent(10,0);got!=0 { t.Fatalf("metricPercent with zero total = %v, want 0",got) }
 if got:=metricPercent(25,100);got!=25 { t.Fatalf("metricPercent = %v, want 25",got) }
}
