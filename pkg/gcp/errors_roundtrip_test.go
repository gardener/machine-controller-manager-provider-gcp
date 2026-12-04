// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gcp

import (
	"fmt"
	"net/http"

	"github.com/gardener/machine-controller-manager/pkg/util/provider/machinecodes/codes"
	"github.com/gardener/machine-controller-manager/pkg/util/provider/machinecodes/status"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/api/compute/v1"
	"google.golang.org/api/googleapi"

	errors2 "github.com/gardener/machine-controller-manager-provider-gcp/pkg/gcp/errors"
)

// These tests check the code machine-controller-manager reads back from the error
// returned by the driver, which is what cluster-autoscaler acts on.
var _ = Describe("prepareErrorf with machine-controller-manager status parsing", func() {
	DescribeTable("resulting machine code",
		func(err error, wantCode codes.Code) {
			s, ok := status.FromError(prepareErrorf(err, "Create machine %q failed", "dummy-machine"))
			Expect(ok).To(BeTrue())
			Expect(s.Code()).To(Equal(wantCode))
		},
		Entry("operation stockout",
			errors2.ClassifyOperationErrors([]*compute.OperationErrorErrors{{Code: "ZONE_RESOURCE_POOL_EXHAUSTED", Message: "The zone 'projects/p/zones/z' does not have enough resources available to fulfill the request."}}),
			codes.ResourceExhausted),
		Entry("wrapped resource exhausted error",
			fmt.Errorf("wait for operation: %w", &errors2.MachineResourceExhaustedError{Msg: "zone exhausted"}),
			codes.ResourceExhausted),
		Entry("synchronous stockout with balanced brackets in the message",
			errors2.ClassifyInsertError(&googleapi.Error{Code: http.StatusServiceUnavailable, Message: "zone exhausted [details]",
				Details: []interface{}{map[string]interface{}{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "domain": "compute.googleapis.com", "reason": "vm_availability"}}}),
			codes.ResourceExhausted),
		Entry("not found",
			&errors2.MachineNotFoundError{Name: "dummy-machine"},
			codes.NotFound),
		Entry("generic failure",
			errors2.ClassifyOperationErrors([]*compute.OperationErrorErrors{{Code: "INVALID_FIELD_VALUE", Message: "invalid value"}}),
			codes.Internal),
	)
})
