package ocpp16_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/lorenzodonini/ocpp-go/ocpp"
	ocpp16 "github.com/lorenzodonini/ocpp-go/ocpp1.6"
	"github.com/lorenzodonini/ocpp-go/ocpp1.6/core"
	ocpp2 "github.com/lorenzodonini/ocpp-go/ocpp2.0.1"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/authorization"
	"github.com/lorenzodonini/ocpp-go/ocppj"
)

// TestDialectIsPerEndpoint runs a 1.6 and a 2.0.1 endpoint in one process, as an application does that
// serves both versions. The formation violation code used to be the package-level ocppj.FormationViolation,
// which every Start() overwrote. So concurrent starts were a data race (reported by -race on any
// interleaving), and the last endpoint to start decided the code for all of them.
// Each endpoint now has its own dialect, set by its constructor.
func TestDialectIsPerEndpoint(t *testing.T) {
	t.Parallel()

	// A 1.6 and a 2.0.1 server, plus a 1.6 charge point whose connect fails, so that
	// Start returns without spawning its callback goroutine.
	server16 := ocppj.NewServer(newMockServer(), nil, nil, core.Profile)
	cs16 := ocpp16.NewCentralSystem(server16, newMockServer())
	server2 := ocppj.NewServer(newMockServer(), nil, nil, authorization.Profile)
	csms2 := ocpp2.NewCSMS(server2, newMockServer())
	wsClient := &MockWebsocketClient{}
	wsClient.On("Start", mock.AnythingOfType("string")).Return(errors.New("not connected"))
	client16 := ocppj.NewClient("test_id", wsClient, nil, nil, core.Profile)
	cp16 := ocpp16.NewChargePoint("test_id", client16, wsClient)

	var wg sync.WaitGroup
	wg.Go(func() { cs16.Start(8887, "somePath") })
	wg.Go(func() { csms2.Start(8888, "somePath") })
	wg.Go(func() { _ = cp16.Start("ws://localhost:8887") })
	wg.Wait()

	tests := []struct {
		name     string
		endpoint *ocppj.Endpoint
		wantCode ocpp.ErrorCode
	}{
		{name: "1.6 central system", endpoint: &server16.Endpoint, wantCode: ocppj.FormatViolationV16},
		{name: "1.6 charge point", endpoint: &client16.Endpoint, wantCode: ocppj.FormatViolationV16},
		{name: "2.0.1 CSMS", endpoint: &server2.Endpoint, wantCode: ocppj.FormatViolationV2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Too short to be an OCPP-J message: rejected with the formation violation code.
			_, err := tt.endpoint.ParseMessage([]interface{}{2.0, "1234"}, nil)

			var ocppErr *ocpp.Error
			require.ErrorAs(t, err, &ocppErr)
			assert.Equal(t, tt.wantCode, ocppErr.Code)
		})
	}
}

func newMockServer() *MockWebsocketServer {
	s := &MockWebsocketServer{}
	s.On("Start", mock.AnythingOfType("int"), mock.AnythingOfType("string")).Return()
	return s
}
