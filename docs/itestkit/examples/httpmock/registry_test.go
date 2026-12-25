package httpmockexample

import (
	"github.com/n-r-w/itestkit/v2"
	itestkithttpmock "github.com/n-r-w/itestkit/v2/httpmock"
)

// newRegistry combines HTTP mock preset handlers with the example action handler.
func newRegistry() (itestkit.HandlerRegistry[*harness], error) {
	return itestkithttpmock.NewRegistry(map[string]itestkit.Handler[*harness]{
		"CreateOrder": createOrderHandler{},
	})
}
