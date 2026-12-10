package responder_test

import (
	"encoding/json"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	. "github.com/mini-maxit/worker/internal/rabbitmq/responder"
	"github.com/mini-maxit/worker/pkg/messages"
	"github.com/mini-maxit/worker/pkg/solution"
	"github.com/mini-maxit/worker/tests/mocks"
)

func TestPublishTaskErrorToResponseQueue(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockCh := mocks.NewMockChannel(ctrl)
	r := NewResponder(mockCh, 10)

	published := make(chan amqp.Publishing, 1)
	mockCh.EXPECT().Publish("", "resp", false, false, gomock.Any()).
		DoAndReturn(func(_, _ string, _, _ bool, pub amqp.Publishing) error {
			published <- pub
			return nil
		}).Times(1)

	require.NoError(t, r.PublishTaskErrorToResponseQueue("task", "mid-1", "resp", errors.New("sandbox exploded")))
	pub := <-published
	require.NoError(t, r.Close())

	var resp messages.ResponseQueueMessage
	require.NoError(t, json.Unmarshal(pub.Body, &resp))
	assert.Equal(t, "task", resp.Type)
	assert.Equal(t, "mid-1", resp.MessageID)
	assert.True(t, resp.Ok, "task errors are delivered as a task result, not a transport error")

	var result solution.Result
	require.NoError(t, json.Unmarshal(resp.Payload, &result))
	assert.Equal(t, solution.InternalError, result.StatusCode)
	assert.Equal(t, "sandbox exploded", result.Message)
	assert.Empty(t, result.TestResults)
}
