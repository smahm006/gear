package engine

import (
	"context"
	"sync"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

// alwaysFailModule fails its write call for every host - used to assert
// that a play aborts once no host remains live.
type alwaysFailModule struct {
	failErr error
}

func (m *alwaysFailModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *alwaysFailModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}

func (m *alwaysFailModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}

func (m *alwaysFailModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}

func (m *alwaysFailModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, m.failErr
}

// partialChangeModule creates the resource but reports failure, so a retry must
// query again to see the change.
type partialChangeModule struct {
	mu      sync.Mutex
	applied bool
	queries int
	creates int
}

func (m *partialChangeModule) Counts() (queries, creates int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.queries, m.creates
}

func (m *partialChangeModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queries++
	if m.applied {
		return &exchange.TaskRequest{Type: exchange.IsMatched}, nil
	}
	return &exchange.TaskRequest{Type: exchange.NeedsCreation}, nil
}

func (m *partialChangeModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.mu.Lock()
	m.applied = true
	m.creates++
	m.mu.Unlock()
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = "partial"
	return resp, nil
}
func (m *partialChangeModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *partialChangeModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *partialChangeModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
