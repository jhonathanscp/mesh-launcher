package downloader

import (
	"testing"

	"golang.org/x/time/rate"
)

// Regressão: limiter nil quebrava o anacrolix/torrent.NewClient no Windows
// (setRateLimiterBursts chama Burst() sem checar nil) — o app fechava
// silenciosamente no startup com o limite padrão 0 (ilimitado).
func TestKbpsToLimiterZeroIsInfNotNil(t *testing.T) {
	lim := kbpsToLimiter(0)
	if lim == nil {
		t.Fatal("kbpsToLimiter(0) não pode ser nil (panic no torrent.NewClient)")
	}
	if lim.Limit() != rate.Inf {
		t.Errorf("limite 0 deveria ser Inf, veio %v", lim.Limit())
	}
	_ = lim.Burst() // não deve panicar

	neg := kbpsToLimiter(-50)
	if neg == nil || neg.Limit() != rate.Inf {
		t.Errorf("limite negativo deveria ser Inf não-nil: %v", neg)
	}

	finite := kbpsToLimiter(100)
	if finite == nil || finite.Limit() != rate.Limit(100_000) {
		t.Errorf("100 KB/s deveria ser 100000 B/s: %v", finite)
	}
	if finite.Burst() <= 0 {
		t.Errorf("burst deveria ser positivo: %d", finite.Burst())
	}
}
