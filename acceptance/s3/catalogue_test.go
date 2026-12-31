package s3_test

import (
	"context"
	"testing"

	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stepport/stepport-go/acceptance/internal/catalogue"
	"github.com/stepport/stepport-go/s3"
)

const bucket = "playground-reports"

func reportBindings() []s3.Binding {
	return []s3.Binding{
		{Name: "report", Template: "reports/${reportId}.json", Variables: []string{"reportId"}},
		{Name: "expiring", Template: "reports/${expiryId}.json", Variables: []string{"expiryId"}},
		{Name: "next", Template: "reports/${nextId}.json", Variables: []string{"nextId"}},
	}
}

type offlineReader struct{ t *testing.T }

func (r offlineReader) GetObject(context.Context, *awss3.GetObjectInput, ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	r.t.Error("catalogue discovery attempted an S3 read")
	return nil, nil
}

func TestS3Catalogue(t *testing.T) {
	cfg := s3.Config{Reader: offlineReader{t}, Bucket: bucket, Prefix: "runs/example/", MaxBytes: 64 << 10}
	catalogue.CheckPayment(t, s3.New(cfg, reportBindings()...), "")
}
