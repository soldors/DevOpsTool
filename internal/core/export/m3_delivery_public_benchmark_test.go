package export

import (
	"context"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/result"
)

func BenchmarkDeliveryOrderDirect10000x48(b *testing.B) {
	view := result.New(deliveryBenchmarkSnapshot())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deliveryBenchmarkOrderSink = view.Order()
	}
}

func BenchmarkDeliveryFreezePublic10000x48(b *testing.B) {
	req := deliveryBenchmarkRequest(b, deliveryBenchmarkSnapshot(), nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		frozen, err := Freeze(req)
		if err != nil {
			b.Fatal(err)
		}
		deliveryBenchmarkAnySink = frozen
	}
}

func BenchmarkDeliveryPrepareFrozen10000x48(b *testing.B) {
	frozen, err := Freeze(deliveryBenchmarkRequest(b, deliveryBenchmarkSnapshot(), nil))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		prep, err := frozen.Prepare()
		if err != nil {
			b.Fatal(err)
		}
		deliveryBenchmarkBytesSink = prep.EstimatedBytes
	}
}

func BenchmarkDeliveryWriteFrozen10000x48(b *testing.B) {
	frozen, err := Freeze(deliveryBenchmarkRequest(b, deliveryBenchmarkSnapshot(), nil))
	if err != nil {
		b.Fatal(err)
	}
	svc := NewService(core.NewDispatcher())
	b.Cleanup(svc.Close)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := svc.StartSyncFrozen(context.Background(), frozen); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDeliveryFrozenPipeline10000x48(b *testing.B) {
	req := deliveryBenchmarkRequest(b, deliveryBenchmarkSnapshot(), nil)
	svc := NewService(core.NewDispatcher())
	b.Cleanup(svc.Close)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		frozen, err := Freeze(req)
		if err != nil {
			b.Fatal(err)
		}
		prep, err := frozen.Prepare()
		if err != nil {
			b.Fatal(err)
		}
		deliveryBenchmarkIntSink = frozen.Overview().LoadedRows
		deliveryBenchmarkBytesSink = prep.EstimatedBytes
		if _, err := svc.StartSyncFrozen(context.Background(), frozen); err != nil {
			b.Fatal(err)
		}
	}
}
