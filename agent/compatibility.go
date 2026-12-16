package agent

import (
	"encoding/hex"
	"errors"
	"reflect"
)

// CheckExecutionCompatibility compares already measured identities. It performs
// no IO. A zero native identity is never a wildcard for isolated execution.
func CheckExecutionCompatibility(actual, expected *ExecutionIdentity) error {
	var a, e ExecutionIdentity
	if actual != nil {
		a = *actual
	}
	if expected != nil {
		e = *expected
	}
	valid := func(id ExecutionIdentity) bool {
		if id == (ExecutionIdentity{}) {
			return true
		}
		return id.Kind != "" && id.Version != "" && validIdentityDigest(id.RuntimeSHA256) &&
			(id.PolicySHA256 == "" || validIdentityDigest(id.PolicySHA256)) &&
			(id.CompatibilitySHA256 == "" || id.Kind == "srt" && validIdentityDigest(id.CompatibilitySHA256))
	}
	if !valid(a) || !valid(e) {
		return errors.New("invalid execution identity")
	}
	samePolicy := a.PolicySHA256 == e.PolicySHA256 ||
		(a.Kind == "srt" && a.PolicySHA256 != "" && e.PolicySHA256 != "" && a.EquivalentPolicySHA256 == e.PolicySHA256)
	if a.Kind != e.Kind || a.Version != e.Version || !samePolicy {
		return errors.New("execution implementation or policy changed")
	}
	// Two supplied compatibility identities cannot fall back to the full digest.
	if a.CompatibilitySHA256 != "" && e.CompatibilitySHA256 != "" {
		if a.CompatibilitySHA256 != e.CompatibilitySHA256 && a.EquivalentCompatibilitySHA256 != e.CompatibilitySHA256 {
			return errors.New("execution compatibility changed")
		}
		return nil
	}
	if (a.CompatibilitySHA256 == "") != (e.CompatibilitySHA256 == "") {
		return errors.New("execution compatibility identity is missing; offline maintenance required")
	}
	if a.RuntimeSHA256 != e.RuntimeSHA256 {
		return errors.New("execution runtime changed")
	}
	return nil
}

func validIdentityDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

// CheckRuntimeCompatibility checks exactly the fields observed by InspectRuntime.
// It cannot assert an ACP Agent identity absent from that inspection; the saved
// probe and the actual ACP handshake retain that responsibility.
func CheckRuntimeCompatibility(actual, expected RuntimeIdentity) error {
	if err := CheckExecutionCompatibility(actual.Execution, expected.Execution); err != nil {
		return err
	}
	actual.Execution, expected.Execution = nil, nil
	if actual.Agent == (Artifact{}) {
		expected.Agent = Artifact{}
	}
	if !reflect.DeepEqual(actual, expected) {
		return errors.New("agent installation changed after model validation")
	}
	return nil
}
