package rabbitmq_test

import (
	"testing"
	"time"

	"github.com/stepport/stepport-go/acceptance/internal/catalogue"
	"github.com/stepport/stepport-go/rabbitmq"
)

func observer(url string) rabbitmq.Config {
	return rabbitmq.Config{URL: url, SetupTimeout: 5 * time.Second, CleanupTimeout: 3 * time.Second, MaxDeliveries: 32, MaxBodyBytes: 64 << 10, MaxTotalBytes: 1 << 20}
}

func events() rabbitmq.Binding {
	return rabbitmq.Binding{Name: "authorizations", Exchange: "payment.events", Key: "payment.authorized.v1", AdditionalKeys: []string{"payment.authorized.v2"}}
}

func TestRabbitMQCatalogue(t *testing.T) {
	catalogue.CheckPayment(t, rabbitmq.New(observer("amqp://observer:synthetic@localhost/test"), events()), "")
}
