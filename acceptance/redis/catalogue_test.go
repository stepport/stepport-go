package redis_test

import (
	"testing"
	"time"

	"github.com/stepport/stepport-go/acceptance/internal/catalogue"
	"github.com/stepport/stepport-go/redis"
)

func TestRedisCatalogue(t *testing.T) {
	replay := redis.Config{
		Name: "paymentReplay", Addr: "127.0.0.1:6379", Password: "synthetic",
		RunID: "22222222-2222-4222-8222-222222222222", BeforeCreate: time.Unix(1700000000, 0),
	}
	catalogue.CheckPayment(t, redis.NewRecords(redis.Reader{
		Addr: replay.Addr, Username: "report_reader", Password: "synthetic-report", Replay: &replay,
	}, reportRecord(replay.RunID)), "@P31")
}

func reportRecord(runID string) redis.Record {
	return redis.Record{
		Name: "reportResult", Prefix: "playground:" + runID + ":reports:",
		Bindings: []string{"reportId"}, Format: redis.JSON, TTL: 120 * time.Second,
	}
}
