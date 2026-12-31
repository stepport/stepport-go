package s3reader

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/stepport/stepport-go"
)

func TestVerifiedResultLifetime(t *testing.T) {
	var retained *scope
	cfg := profile(func(context.Context, string, string) (*s3.GetObjectOutput, error) {
		return reply("{}"), nil
	})
	suite := stepport.New()
	suite.Use(New(cfg, definition(), Binding{Name: "other", Template: "another"}), testSteps{check: func(ctx context.Context) error {
		sc, _ := stepport.FromContext(ctx)
		if err := sc.Set("reportId", "A"); err != nil {
			return err
		}
		target, err := Begin(ctx, "report")
		if err != nil {
			return err
		}
		retained = target.scope
		got, err := target.Read(ctx)
		if err != nil {
			return err
		}
		got.Metadata["extra"] = "unselected"
		selected := map[string]string{"version": "1"}
		if err := target.Retain(ctx, got, true, selected); err != nil {
			return err
		}
		got.Body[0] = '!'
		got.Metadata["version"] = "2"
		if _, err := observe(ctx, "other"); err != nil {
			return err
		}
		result := retained.verified["report"]
		if result.key != "runs/test-A/reports/A.json" || result.body != "{}" || !result.json || !maps.Equal(result.metadata, selected) {
			return errors.New("lost or aliased verified result")
		}
		if err := sc.Set("reportId", "../invalid"); err != nil {
			return err
		}
		if _, err := Begin(ctx, "report"); err == nil || len(retained.verified) != 0 {
			return errors.New("invalid binding left a previous match available")
		}
		other, err := Begin(ctx, "other")
		if err != nil {
			return err
		}
		got, err = other.Read(ctx)
		if err != nil {
			return err
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if err := other.Retain(canceled, got, false, nil); !errors.Is(err, context.Canceled) || len(retained.verified) != 0 {
			return errors.New("retained a canceled match")
		}
		if err := other.Retain(ctx, got, false, nil); err != nil {
			return err
		}
		if value, ok := retained.verified["other"]; !ok || value.json || len(value.metadata) != 0 {
			return errors.New("raw comparison exposed JSON or unselected metadata")
		}
		if _, err := observe(ctx, "other"); err != nil || len(retained.verified) != 0 {
			return errors.New("presence check left a previous match available")
		}
		return other.Retain(ctx, got, false, nil)
	}})
	if status, _ := runExisting(t.Context(), suite, "progress"); status != 0 || retained == nil || retained.verified != nil {
		t.Fatal("verified result lifetime or cleanup failed")
	}
}
