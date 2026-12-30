// Package s3reader binds a suite-supplied read-only client to exact object keys.
package s3reader

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/stepport/stepport-go"
)

// Config is trusted suite input. ConfirmMissing asserts that the bucket and
// permissions have been checked for this exact prefix. It never turns a
// generic 404 into proof of absence.
type Config struct {
	Reader         Reader
	Bucket, Prefix string
	MaxBytes       int
	ConfirmMissing bool
}

// Binding maps an exact name to a relative key template and an explicit list
// of top-level scenario variables. No feature value is interpreted as a path.
type Binding struct {
	Name, Template string
	Variables      []string
}

type extension struct {
	cfg      Config
	bindings []Binding
}

// New freezes definitions before registration. The suite owns the reader.
func New(cfg Config, bindings ...Binding) stepport.Extension {
	definitions := slices.Clone(bindings)
	for i := range definitions {
		definitions[i].Variables = slices.Clone(definitions[i].Variables)
	}
	return extension{cfg, definitions}
}

func (extension) Name() string { return "s3" }

var (
	identifier  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	segment     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	bucketName  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	placeholder = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]{0,62})\}`)
)

const maxKey = 1024

func validBucket(name string) bool {
	_, err := netip.ParseAddr(name)
	return err != nil && bucketName.MatchString(name) && !strings.Contains(name, "..")
}

// Check S3 key bytes without interpreting escapes or normalizing segments.
func validKey(key string) bool {
	if key == "" || len(key) > maxKey || !utf8.ValidString(key) || strings.Contains(key, `\`) ||
		strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(key, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func (b Binding) valid(prefix string) bool {
	if !identifier.MatchString(b.Name) || !validKey(b.Template) {
		return false
	}
	names := make(map[string]bool, len(b.Variables))
	for _, name := range b.Variables {
		if !identifier.MatchString(name) || names[name] {
			return false
		}
		names[name] = true
	}
	// Every declaration must be used. Reject malformed and nested tokens,
	// including those left over after replacing the recognized placeholders.
	used := make(map[string]bool)
	minimum := placeholder.ReplaceAllStringFunc(b.Template, func(token string) string {
		used[token[2:len(token)-1]] = true
		return "x"
	})
	if len(names) != len(used) || strings.ContainsAny(minimum, "${}") || len(prefix)+len(minimum) > maxKey {
		return false
	}
	for name := range used {
		if !names[name] {
			return false
		}
	}
	return true
}

func (b Binding) key(sc *stepport.Scenario, prefix string) (string, error) {
	replacements := make([]string, 0, 2*len(b.Variables))
	for _, name := range b.Variables {
		raw, _ := sc.Get(name)
		value, _ := raw.(string)
		if len(value) > maxKey || !segment.MatchString(value) {
			return "", errors.New("invalid S3 binding value")
		}
		replacements = append(replacements, "${"+name+"}", value)
	}
	key := prefix + strings.NewReplacer(replacements...).Replace(b.Template)
	if len(key) > maxKey {
		return "", errors.New("S3 object key exceeds the byte limit")
	}
	return key, nil
}

type scope struct {
	config      Config
	definitions map[string]Binding
}
type scopeKey struct{}

func (e extension) Register(r *stepport.Registry) error {
	cfg := e.cfg
	prefix, ok := strings.CutSuffix(cfg.Prefix, "/")
	if !ok || !validKey(prefix) || strings.ContainsAny(prefix, "{}$") ||
		!validBucket(cfg.Bucket) || !validReader(cfg.Reader) || cfg.MaxBytes < 1 || cfg.MaxBytes > maxBody ||
		len(e.bindings) == 0 {
		return errors.New("invalid S3 reader configuration")
	}
	definitions := make(map[string]Binding, len(e.bindings))
	for _, b := range e.bindings {
		if !b.valid(cfg.Prefix) || definitions[b.Name].Name != "" {
			return errors.New("invalid or duplicate S3 binding")
		}
		definitions[b.Name] = b
	}
	r.Before(func(ctx context.Context) (context.Context, error) {
		sc, _ := stepport.FromContext(ctx)
		s := &scope{cfg, definitions}
		sc.Cleanup(func(context.Context) error {
			*s = scope{}
			return nil
		})
		return context.WithValue(ctx, scopeKey{}, s), nil
	})
	return nil
}

// State distinguishes absence from all failures. The zero value proves nothing.
type State uint8

const (
	Indeterminate State = iota
	Present
	Missing
)

// Observation belongs to one call. No response survives in shared suite state.
type Observation struct {
	State       State
	Body        []byte
	ContentType string
	Metadata    map[string]string
}

// Observe performs one attempt. Invalid inputs fail before reaching the reader.
func Observe(ctx context.Context, name string) (Observation, error) {
	s, ok := ctx.Value(scopeKey{}).(*scope)
	sc, active := stepport.FromContext(ctx)
	if !ok || !active || s.definitions == nil {
		return Observation{}, errors.New("S3 scenario unavailable")
	}
	b, ok := s.definitions[name]
	if !ok {
		return Observation{}, errors.New("unregistered S3 binding")
	}
	cfg := s.config
	key, err := b.key(sc, cfg.Prefix)
	if err != nil {
		return Observation{}, err
	}
	obj, present, err := read(ctx, cfg.Reader, cfg.Bucket, key, cfg.ConfirmMissing, cfg.MaxBytes)
	if err != nil {
		return Observation{}, err
	}
	if !present {
		return Observation{State: Missing}, nil
	}
	return Observation{State: Present, Body: obj.Body, ContentType: obj.ContentType, Metadata: obj.Metadata}, nil
}
