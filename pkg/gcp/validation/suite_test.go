// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package validation_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// TestValidation is the Ginkgo bootstrap for the validation package.
// It also causes plain [testing.T] tests in this package to run under ginkgo -r
// and via make test-unit, though they are not reported in Ginkgo's spec output.
func TestValidation(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "GCP provider validation suite")
}
