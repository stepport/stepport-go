package redis_test

import (
	"testing"
	"time"

	"github.com/stepport/stepport-go/acceptance/internal/catalogue"
	"github.com/stepport/stepport-go/redis"
)

func TestRedisCatalogue(t *testing.T) {
	catalogue.CheckPayment(t, redis.New(redis.Config{
		Name: "paymentReplay", Addr: "127.0.0.1:6379", Password: "synthetic",
		RunID: "22222222-2222-4222-8222-222222222222", BeforeCreate: time.Unix(1700000000, 0),
	}), "@P31")
}
