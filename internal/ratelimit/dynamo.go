package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// dynamoAPI is the slice of the DynamoDB client this package uses, so tests can fake it.
type dynamoAPI interface {
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

// newDynamoClient builds the real client. Tests replace it to cover config failure.
var newDynamoClient = func(ctx context.Context, region string) (dynamoAPI, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(strings.TrimSpace(region)))
	if err != nil {
		return nil, fmt.Errorf("aws config: %w", err)
	}
	return dynamodb.NewFromConfig(cfg), nil
}

// Dynamo counts in the shared talktoben-rate-limit table.
// The key is ip#route#seconds#windowStart. TTL on expires drops old windows.
type Dynamo struct {
	client dynamoAPI
	table  string
	now    func() time.Time
}

// Open loads the default AWS config and counts in table.
func Open(ctx context.Context, region, table string) (*Dynamo, error) {
	table = strings.TrimSpace(table)
	if table == "" {
		return nil, errors.New("rate limit table is required")
	}
	client, err := newDynamoClient(ctx, region)
	if err != nil {
		return nil, err
	}
	return newDynamo(client, table), nil
}

func newDynamo(client dynamoAPI, table string) *Dynamo {
	return &Dynamo{client: client, table: table, now: time.Now}
}

// Allow reports whether callerIP may call route.
// A conditional-check failure is an exhausted window, not an outage.
func (d *Dynamo) Allow(ctx context.Context, callerIP, route string) (bool, error) {
	slots, err := slotsFor(callerIP, route, d.now())
	if err != nil {
		return false, err
	}
	for _, slot := range slots {
		ok, err := d.increment(ctx, slot)
		if err != nil || !ok {
			return ok, err
		}
	}
	return true, nil
}

func (d *Dynamo) increment(ctx context.Context, slot slot) (bool, error) {
	_, err := d.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: slot.key},
		},
		UpdateExpression:    aws.String("ADD hits :one SET expires = :exp"),
		ConditionExpression: aws.String("attribute_not_exists(hits) OR hits < :limit"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":one":   &types.AttributeValueMemberN{Value: "1"},
			":limit": &types.AttributeValueMemberN{Value: strconv.Itoa(slot.limit)},
			":exp":   &types.AttributeValueMemberN{Value: strconv.FormatInt(slot.expires, 10)},
		},
	})
	if err == nil {
		return true, nil
	}
	var limited *types.ConditionalCheckFailedException
	if errors.As(err, &limited) {
		return false, nil
	}
	return false, fmt.Errorf("update rate limit: %w", err)
}
