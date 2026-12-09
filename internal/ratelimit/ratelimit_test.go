package ratelimit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-For", " 198.51.100.9 , 203.0.113.8 ")
	if got := ClientIP(req); got != "203.0.113.8" {
		t.Fatalf("ClientIP() = %q, want the last hop", got)
	}

	req.Header.Set("X-Forwarded-For", " , ")
	req.RemoteAddr = "192.0.2.10:443"
	if got := ClientIP(req); got != "192.0.2.10" {
		t.Fatalf("ClientIP() = %q, want RemoteAddr host", got)
	}

	req.Header.Del("X-Forwarded-For")
	req.RemoteAddr = "[::1]:8080"
	if got := ClientIP(req); got != "::1" {
		t.Fatalf("ClientIP() = %q, want IPv6 host", got)
	}

	req.RemoteAddr = "192.0.2.10"
	if got := ClientIP(req); got != "192.0.2.10" {
		t.Fatalf("ClientIP() = %q, want the raw address", got)
	}
}

func TestMemoryAllowsThenBlocks(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	lim := NewMemoryAt(func() time.Time { return now })
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		allowed, err := lim.Allow(ctx, "203.0.113.8", RouteChat)
		if err != nil || !allowed {
			t.Fatalf("chat %d: allowed=%v err=%v", i, allowed, err)
		}
	}
	allowed, err := lim.Allow(ctx, "203.0.113.8", RouteChat)
	if err != nil || allowed {
		t.Fatalf("11th chat allowed=%v err=%v, want blocked", allowed, err)
	}
	allowed, err = lim.Allow(ctx, "203.0.113.9", RouteChat)
	if err != nil || !allowed {
		t.Fatalf("other address allowed=%v err=%v", allowed, err)
	}

	for i := 0; i < 3; i++ {
		allowed, err = lim.Allow(ctx, "203.0.113.8", RouteAskBen)
		if err != nil || !allowed {
			t.Fatalf("ask ben %d: allowed=%v err=%v", i, allowed, err)
		}
	}
	if allowed, err = lim.Allow(ctx, "203.0.113.8", RouteAskBen); err != nil || allowed {
		t.Fatalf("4th ask ben allowed=%v err=%v, want blocked", allowed, err)
	}
}

func TestMemoryWindowRolloverKeepsTheLongerWindow(t *testing.T) {
	// 1700000100 is on both a minute and a five-minute boundary, so three
	// later minutes stay inside the same five-minute window.
	now := time.Unix(1_700_000_100, 0).UTC()
	lim := NewMemoryAt(func() time.Time { return now })
	ctx := context.Background()
	for minute := 0; minute < 3; minute++ {
		if minute > 0 {
			now = now.Add(61 * time.Second)
		}
		for i := 0; i < 10; i++ {
			if allowed, err := lim.Allow(ctx, "203.0.113.8", RouteChat); err != nil || !allowed {
				t.Fatalf("minute %d chat %d: %v %v", minute, i, allowed, err)
			}
		}
	}
	now = now.Add(61 * time.Second)
	allowed, err := lim.Allow(ctx, "203.0.113.8", RouteChat)
	if err != nil || allowed {
		t.Fatalf("fresh minute still allowed=%v err=%v, five-minute window should be full", allowed, err)
	}
}

func TestMemoryRejectsBadInput(t *testing.T) {
	lim := NewMemoryAt(nil)
	if lim.now == nil {
		t.Fatal("nil clock should fall back to the wall clock")
	}
	if _, err := lim.Allow(context.Background(), "  ", RouteChat); err == nil {
		t.Fatal("blank address should fail")
	}
	if _, err := lim.Allow(context.Background(), "203.0.113.8", "nope"); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown route error = %v", err)
	}
	if NewMemory() == nil {
		t.Fatal("NewMemory() = nil")
	}
}

type scriptDynamo struct {
	outputs []error
	inputs  []*dynamodb.UpdateItemInput
}

func (s *scriptDynamo) UpdateItem(_ context.Context, in *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	s.inputs = append(s.inputs, in)
	i := len(s.inputs) - 1
	if i < len(s.outputs) && s.outputs[i] != nil {
		return nil, s.outputs[i]
	}
	return &dynamodb.UpdateItemOutput{}, nil
}

func TestDynamoAllow(t *testing.T) {
	now := time.Unix(1_700_000_100, 0).UTC()
	fake := &scriptDynamo{}
	lim := newDynamo(fake, "talktoben-rate-limit")
	lim.now = func() time.Time { return now }
	allowed, err := lim.Allow(context.Background(), "203.0.113.8", RouteChat)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if len(fake.inputs) != 2 {
		t.Fatalf("updates = %d, want both chat windows", len(fake.inputs))
	}
	start := now.Unix() / 60 * 60
	gotKey := fake.inputs[0].Key["pk"].(*types.AttributeValueMemberS).Value
	wantKey := "203.0.113.8#chat#60#" + strconv.FormatInt(start, 10)
	if gotKey != wantKey || *fake.inputs[0].TableName != "talktoben-rate-limit" {
		t.Fatalf("key=%q table=%q", gotKey, *fake.inputs[0].TableName)
	}
	if fake.inputs[0].ExpressionAttributeValues[":limit"].(*types.AttributeValueMemberN).Value != "10" {
		t.Fatalf("burst limit = %v", fake.inputs[0].ExpressionAttributeValues[":limit"])
	}

	fake.outputs = []error{&types.ConditionalCheckFailedException{}}
	fake.inputs = nil
	allowed, err = lim.Allow(context.Background(), "203.0.113.8", RouteChat)
	if err != nil || allowed {
		t.Fatalf("exhausted allowed=%v err=%v", allowed, err)
	}
	if len(fake.inputs) != 1 {
		t.Fatalf("stopped after the first window, updates=%d", len(fake.inputs))
	}

	fake.outputs = []error{errors.New("throttled")}
	fake.inputs = nil
	if _, err = lim.Allow(context.Background(), "203.0.113.8", RouteAskBen); err == nil || !strings.Contains(err.Error(), "update rate limit") {
		t.Fatalf("outage error = %v", err)
	}
	if _, err = lim.Allow(context.Background(), "", RouteChat); err == nil {
		t.Fatal("blank address should fail before UpdateItem")
	}
}

func TestOpen(t *testing.T) {
	if _, err := Open(t.Context(), "us-east-2", " "); err == nil {
		t.Fatal("blank table should fail")
	}
	prev := newDynamoClient
	t.Cleanup(func() { newDynamoClient = prev })
	newDynamoClient = func(context.Context, string) (dynamoAPI, error) {
		return nil, errors.New("no creds")
	}
	if _, err := Open(t.Context(), "us-east-2", "talktoben-rate-limit"); err == nil || !strings.Contains(err.Error(), "no creds") {
		t.Fatalf("Open() error = %v", err)
	}
	newDynamoClient = func(context.Context, string) (dynamoAPI, error) {
		return &scriptDynamo{}, nil
	}
	lim, err := Open(t.Context(), "us-east-2", " talktoben-rate-limit ")
	if err != nil || lim.table != "talktoben-rate-limit" {
		t.Fatalf("Open() = %+v, %v", lim, err)
	}
}

func TestDefaultNewDynamoClient(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_CONFIG_FILE", "")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "")
	client, err := newDynamoClient(t.Context(), " us-east-2 ")
	if err != nil || client == nil {
		t.Fatalf("newDynamoClient() = %v, %v", client, err)
	}
}

func TestDefaultNewDynamoClientConfigError(t *testing.T) {
	cfg := t.TempDir() + "/config"
	if err := os.WriteFile(cfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", cfg)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", cfg)
	t.Setenv("AWS_PROFILE", "does-not-exist")
	if _, err := newDynamoClient(t.Context(), "us-east-2"); err == nil || !strings.Contains(err.Error(), "aws config") {
		t.Fatalf("newDynamoClient() error = %v", err)
	}
}
