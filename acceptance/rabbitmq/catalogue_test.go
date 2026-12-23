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

func sender(url, key string) rabbitmq.Publisher {
	return rabbitmq.NewPublisher(rabbitmq.PublisherConfig{
		URL: url, Timeout: 3 * time.Second, CleanupTimeout: 2 * time.Second, MaxBodyBytes: 64 << 10,
	}, rabbitmq.Destination{Name: "refunds", Exchange: "payment.commands", Key: key})
}

func deadLetters() rabbitmq.Binding {
	return rabbitmq.Binding{Name: "dead", Exchange: "payment.dead", Key: "payment.refund.rejected.v1"}
}

func TestRabbitMQCatalogue(t *testing.T) {
	catalogue.CheckPayment(t, sender("amqp://command:synthetic@localhost/test", "payment.refund.v1").WithObserver(observer("amqp://observer:synthetic@localhost/test"), events(), deadLetters()), "")
}
