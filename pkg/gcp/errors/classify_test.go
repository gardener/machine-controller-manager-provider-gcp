// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package errors_test

import (
	"errors"
	"fmt"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/api/compute/v1"
	"google.golang.org/api/googleapi"

	errors2 "github.com/gardener/machine-controller-manager-provider-gcp/pkg/gcp/errors"
)

func errorInfo(domain, reason string) map[string]interface{} {
	return map[string]interface{}{
		"@type":  "type.googleapis.com/google.rpc.ErrorInfo",
		"domain": domain,
		"reason": reason,
	}
}

func isResourceExhausted(err error) bool {
	var exhausted *errors2.MachineResourceExhaustedError
	return errors.As(err, &exhausted)
}

var _ = Describe("ClassifyInsertError", func() {
	DescribeTable("classification",
		func(err error, wantExhausted bool) {
			got := errors2.ClassifyInsertError(err)
			Expect(isResourceExhausted(got)).To(Equal(wantExhausted))
			if !wantExhausted {
				Expect(got).To(BeIdenticalTo(err))
			}
		},
		Entry("machine type not offered in zone",
			&googleapi.Error{Code: http.StatusBadRequest, Message: "The specified machine type 'n4-standard-4' does not exist in zone 'europe-west4-c'."}, true),
		Entry("wrapped googleapi.Error",
			fmt.Errorf("insert: %w", &googleapi.Error{Code: http.StatusBadRequest, Message: "Machine type does not exist in zone 'europe-west4-c'"}), true),
		Entry("machine type not offered in zone, reported as invalid field value",
			&googleapi.Error{Code: http.StatusBadRequest, Message: "Invalid value for field 'resource.machineType': 'zones/europe-west4-c/machineTypes/n4-standard-4'. Machine type with name 'n4-standard-4' does not exist in zone 'europe-west4-c'."}, true),
		Entry("stockout ErrorInfo in details",
			&googleapi.Error{Code: http.StatusServiceUnavailable, Message: "The zone does not have enough resources",
				Details: []interface{}{errorInfo("compute.googleapis.com", "ZONE_RESOURCE_POOL_EXHAUSTED_WITH_DETAILS")}}, true),
		Entry("comma-separated stockout reason tokens",
			&googleapi.Error{Code: http.StatusServiceUnavailable, Message: "stockout",
				Details: []interface{}{errorInfo("compute.googleapis.com", "vm_availability,persistent_disk_availability")}}, true),
		Entry("storage pool exhausted",
			&googleapi.Error{Code: http.StatusBadRequest, Message: "Disk operation failed because the storage pool does not have enough remaining capacity."}, true),
		Entry("capacity reason from a foreign domain",
			&googleapi.Error{Code: http.StatusServiceUnavailable, Message: "unavailable",
				Details: []interface{}{errorInfo("example.com", "ZONE_RESOURCE_POOL_EXHAUSTED")}}, false),
		Entry("rate limit is not treated as capacity",
			&googleapi.Error{Code: http.StatusTooManyRequests, Message: "Rate Limit Exceeded"}, false),
		Entry("generic bad request",
			&googleapi.Error{Code: http.StatusBadRequest, Message: "Invalid value for field 'resource.zone'"}, false),
		Entry("non-googleapi error",
			errors.New("connection reset by peer"), false),
	)
})

var _ = Describe("ClassifyOperationErrors", func() {
	DescribeTable("classification",
		func(opErrors []*compute.OperationErrorErrors, wantExhausted bool, wantMsg string) {
			got := errors2.ClassifyOperationErrors(opErrors)
			Expect(got).To(HaveOccurred())
			Expect(isResourceExhausted(got)).To(Equal(wantExhausted))
			Expect(got.Error()).To(Equal(wantMsg))
		},
		Entry("zone stockout",
			[]*compute.OperationErrorErrors{{Code: "ZONE_RESOURCE_POOL_EXHAUSTED", Message: "zone exhausted"}}, true, "zone exhausted"),
		Entry("regional stockout with details",
			[]*compute.OperationErrorErrors{{Code: "REGION_RESOURCE_POOL_EXHAUSTED_WITH_DETAILS", Message: "region exhausted"}}, true, "region exhausted"),
		Entry("insufficient capacity",
			[]*compute.OperationErrorErrors{{Code: "INSUFFICIENT_CAPACITY", Message: "no capacity"}}, true, "no capacity"),
		Entry("quota keeps mapping to ResourceExhausted",
			[]*compute.OperationErrorErrors{{Code: "QUOTA_EXCEEDED", Message: "Quota 'CPUS' exceeded"}}, true, "Quota 'CPUS' exceeded"),
		Entry("stockout is not the last error",
			[]*compute.OperationErrorErrors{
				{Code: "ZONE_RESOURCE_POOL_EXHAUSTED", Message: "zone exhausted"},
				{Code: "SOMETHING_ELSE", Message: "follow-up error"},
			}, true, "zone exhausted; follow-up error"),
		Entry("storage pool exhausted reported as UNSUPPORTED_OPERATION",
			[]*compute.OperationErrorErrors{{Code: "UNSUPPORTED_OPERATION",
				Message: "Disk operation failed because the storage pool does not have enough remaining provisioned IOPS."}}, true,
			"Disk operation failed because the storage pool does not have enough remaining provisioned IOPS."),
		Entry("stockout only visible in ErrorInfo",
			[]*compute.OperationErrorErrors{{Code: "SOME_NEW_CODE", Message: "no vm",
				ErrorDetails: []*compute.OperationErrorErrorsErrorDetails{{ErrorInfo: &compute.ErrorInfo{Domain: "compute.googleapis.com", Reason: "resource_availability"}}}}},
			true, "no vm"),
		Entry("documented comma-separated reason tokens",
			[]*compute.OperationErrorErrors{{Code: "SOME_NEW_CODE", Message: "no vm",
				ErrorDetails: []*compute.OperationErrorErrorsErrorDetails{{ErrorInfo: &compute.ErrorInfo{Domain: "compute.googleapis.com", Reason: "cpu_availability,local_ssd_availability"}}}}},
			true, "no vm"),
		Entry("configuration_availability takes the fast path too",
			[]*compute.OperationErrorErrors{{Code: "SOME_NEW_CODE", Message: "unsupported configuration",
				ErrorDetails: []*compute.OperationErrorErrorsErrorDetails{{ErrorInfo: &compute.ErrorInfo{Domain: "compute.googleapis.com", Reason: "configuration_availability"}}}}},
			true, "unsupported configuration"),
		Entry("generic stockout reason",
			[]*compute.OperationErrorErrors{{Code: "SOME_NEW_CODE", Message: "no vm",
				ErrorDetails: []*compute.OperationErrorErrorsErrorDetails{{ErrorInfo: &compute.ErrorInfo{Domain: "compute.googleapis.com", Reason: "stockout"}}}}},
			true, "no vm"),
		Entry("zone_availability reason",
			[]*compute.OperationErrorErrors{{Code: "SOME_NEW_CODE", Message: "zone unavailable",
				ErrorDetails: []*compute.OperationErrorErrorsErrorDetails{{ErrorInfo: &compute.ErrorInfo{Domain: "compute.googleapis.com", Reason: "zone_availability"}}}}},
			true, "zone unavailable"),
		Entry("reason tokens separated by comma and space",
			[]*compute.OperationErrorErrors{{Code: "SOME_NEW_CODE", Message: "no vm",
				ErrorDetails: []*compute.OperationErrorErrorsErrorDetails{{ErrorInfo: &compute.ErrorInfo{Domain: "compute.googleapis.com", Reason: "cpu_availability, memory_availability"}}}}},
			true, "no vm"),
		Entry("generic failure",
			[]*compute.OperationErrorErrors{{Code: "INVALID_FIELD_VALUE", Message: "invalid value"}}, false, "invalid value"),
		Entry("nil entries are skipped",
			[]*compute.OperationErrorErrors{nil, {Code: "ZONE_RESOURCE_POOL_EXHAUSTED", Message: "zone exhausted"}}, true, "zone exhausted"),
		Entry("empty error list does not panic",
			[]*compute.OperationErrorErrors{}, false, "operation failed without error details"),
		Entry("nil error list does not panic",
			nil, false, "operation failed without error details"),
	)
})
