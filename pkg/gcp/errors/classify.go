// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package errors

import (
	"errors"
	"google.golang.org/api/compute/v1"
	"google.golang.org/api/googleapi"
	"strings"
)

// computeErrorDomain is the google.rpc.ErrorInfo domain used by GCE.
const computeErrorDomain = "compute.googleapis.com"

// capacityErrorCodes are GCE error codes that signal a lack of capacity for the
// requested resources in the target location. GCE reports them as the code of an
// operation error or as the reason of a google.rpc.ErrorInfo.
//
// Unless noted otherwise, the codes are listed in the Compute Engine error catalog:
// https://cloud.google.com/compute/docs/reference/rest/v1/errors
// See also:
// https://cloud.google.com/compute/docs/troubleshooting/troubleshooting-resource-availability
// https://cloud.google.com/compute/docs/troubleshooting/troubleshooting-reservation-consumption
var capacityErrorCodes = map[string]struct{}{
	"RESOURCE_POOL_EXHAUSTED":                                    {},
	"ZONE_RESOURCE_POOL_EXHAUSTED":                               {},
	"ZONE_RESOURCE_POOL_EXHAUSTED_WITH_DETAILS":                  {},
	"REGION_RESOURCE_POOL_EXHAUSTED_WITH_DETAILS":                {},
	"POOL_CAPACITY_INSUFFICIENT":                                 {},
	"POOL_CAPACITY_INSUFFICIENT_WITH_RESERVATION_AFFINITY":       {},
	"PLACEMENT_CONSTRAINTS_INFEASIBLE":                           {},
	"PLACEMENT_CONSTRAINTS_INFEASIBLE_WITH_RESERVATION_AFFINITY": {},
	"PLACEMENT_POLICY_CAPACITY_INSUFFICIENT":                     {},
	"MACHINE_UNAVAILABLE_IN_RESERVATION":                         {},
	// Not listed in the error catalog, but returned by the Compute Engine API for
	// capacity shortages: INSUFFICIENT_CAPACITY e.g. for exhausted Hyperdisk storage
	// pools, QUEUING_INFEASIBLE_NO_CAPACITY and REQUEST_EXCEEDS_CAPACITY for queued
	// and regional capacity requests.
	"INSUFFICIENT_CAPACITY":          {},
	"QUEUING_INFEASIBLE_NO_CAPACITY": {},
	"REQUEST_EXCEEDS_CAPACITY":       {},
}

// capacityReasonTokens are root causes GCE may put into a stockout ErrorInfo.reason,
// which can be a comma-separated list of lower_snake_case tokens. See
// https://cloud.google.com/compute/docs/troubleshooting/troubleshooting-resource-availability#reasons-recommendations
// If any one of these tokens appears, the error is treated as ResourceExhausted.
var capacityReasonTokens = map[string]struct{}{
	"cpu_availability":       {},
	"gpu_availability":       {},
	"local_ssd_availability": {},
	"memory_availability":    {},
	"resource_availability":  {},
	// configuration_availability means the zone doesn't support the requested configuration, not
	// a capacity problem, still we keep it as ResourceExhausted so that cluster-autoscaler backs
	// off the node group quickly and tries another zone or pool.
	// TODO: handle together with machineTypeNotInZoneMessage (codes.InvalidArgument).
	"configuration_availability": {},
	// Not listed in the documentation above, but returned by the Compute Engine API.
	"vm_availability":              {},
	"persistent_disk_availability": {},
	"stockout":                     {},
	"zone_availability":            {},
}

// storagePoolExhaustedMessage is part of the messages GCE returns (as
// UNSUPPORTED_OPERATION) when a Hyperdisk storage pool lacks provisioned capacity,
// IOPS or throughput. See https://cloud.google.com/compute/docs/disks/storage-pools
const storagePoolExhaustedMessage = "storage pool does not have enough remaining"

// machineTypeNotInZoneMessage is part of the message GCE returns when the machine type
// is not offered in the zone (error MACHINE_TYPE_UNSUPPORTED, HTTP 400, see
// https://cloud.google.com/compute/docs/reference/rest/v1/errors). Not a capacity problem, but
// kept as ResourceExhausted so that cluster-autoscaler backs off quickly.
// TODO: map this and the configuration_availability reason token to codes.InvalidArgument
// once gardener/autoscaler handles that code as fail-fast path.
const machineTypeNotInZoneMessage = "does not exist in zone"

// ClassifyInsertError classifies an error returned synchronously by the Compute Engine
// instances.insert call (https://cloud.google.com/compute/docs/reference/rest/v1/instances/insert).
// It returns a *MachineResourceExhaustedError for capacity and quota errors (detected via
// google.rpc.ErrorInfo), exhausted storage pools, and machine types not offered in the zone,
// and the original error otherwise.
func ClassifyInsertError(err error) error {
	var gerr *googleapi.Error
	// If the error is not a googleapi.Error, return it as is.
	if !errors.As(err, &gerr) {
		return err
	}
	// Check for defined errors.
	if strings.Contains(gerr.Message, machineTypeNotInZoneMessage) ||
		strings.Contains(gerr.Message, storagePoolExhaustedMessage) ||
		hasCapacityErrorInfo(gerr.Details) {
		return &MachineResourceExhaustedError{Msg: err.Error()}
	}
	// If the error is a googleapi.Error but not a defined one, return it as is.
	return err
}

// ClassifyOperationErrors classifies the errors of a finished GCE operation. All errors
// are considered, not only the last one. It returns a *MachineResourceExhaustedError if
// any of them indicates a capacity or quota problem, and a plain error otherwise.
func ClassifyOperationErrors(opErrors []*compute.OperationErrorErrors) error {
	var (
		messages  []string
		exhausted bool
	)
	for _, opErr := range opErrors {
		if opErr == nil {
			continue
		}
		messages = append(messages, opErr.Message)
		exhausted = exhausted || isCapacityOperationError(opErr)
	}
	if len(messages) == 0 {
		return errors.New("operation failed without error details")
	}

	msg := strings.Join(messages, "; ")
	if exhausted {
		return &MachineResourceExhaustedError{Msg: msg}
	}
	return errors.New(msg)
}

func isCapacityOperationError(opErr *compute.OperationErrorErrors) bool {
	if isCapacityCode(opErr.Code) || strings.Contains(opErr.Message, storagePoolExhaustedMessage) {
		return true
	}
	for _, detail := range opErr.ErrorDetails {
		if detail != nil && detail.ErrorInfo != nil &&
			isCapacityErrorInfo(detail.ErrorInfo.Domain, detail.ErrorInfo.Reason) {
			return true
		}
	}
	return false
}

// hasCapacityErrorInfo checks the details of a googleapi.Error, which are decoded
// from JSON, for a google.rpc.ErrorInfo signalling a capacity problem.
func hasCapacityErrorInfo(details []interface{}) bool {
	for _, detail := range details {
		fields, ok := detail.(map[string]interface{})
		if !ok || fields["@type"] != "type.googleapis.com/google.rpc.ErrorInfo" {
			continue
		}
		domain, _ := fields["domain"].(string)
		reason, _ := fields["reason"].(string)
		if isCapacityErrorInfo(domain, reason) {
			return true
		}
	}
	return false
}

// isCapacityCode reports whether code is a known capacity error code. Codes containing
// QUOTA are included to keep the existing behaviour of mapping quota errors to ResourceExhausted.
// TODO: quota is project- or region-wide, so failing over to another zone doesn't help;
// consider a separate code once gardener/autoscaler distinguishes error classes.
func isCapacityCode(code string) bool {
	_, ok := capacityErrorCodes[code]
	return ok || strings.Contains(code, "QUOTA")
}

func isCapacityErrorInfo(domain, reason string) bool {
	if domain != computeErrorDomain {
		return false
	}
	if isCapacityCode(reason) {
		return true
	}
	for _, token := range strings.Split(reason, ",") {
		if _, ok := capacityReasonTokens[strings.TrimSpace(token)]; ok {
			return true
		}
	}
	return false
}
