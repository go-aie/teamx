package platform

import internal "github.com/go-aie/teamx/internal/platform"

// Native evidence and durable ownership values used by notification authors.
// These are the same values used by the application; no parallel identity model.
type RoomIdentity = internal.RoomIdentity
type SourceRef = internal.SourceRef
type ExternalID = internal.ExternalID
type ObjectReference = internal.ObjectReference
type NotificationReference = internal.NotificationReference
type IdentityScope = internal.IdentityScope
type AccountIdentity = internal.AccountIdentity
type CLIProfile = internal.CLIProfile

var ErrCredential = internal.ErrCredential

type Validation = internal.Validation

type TargetActionRequest = internal.TargetActionRequest

type TargetActionResult = internal.TargetActionResult

type TargetIdentity = internal.TargetIdentity

type NativeIdentity = internal.NativeIdentity

type TargetResolution = internal.TargetResolution

type ReferenceCapabilities = internal.ReferenceCapabilities

type Operation = internal.Operation

type ActionCapability = internal.ActionCapability

type ActionSpec = internal.ActionSpec

type RetryPolicy = internal.RetryPolicy

type AccessContext = internal.AccessContext

type TargetActionInspection = internal.TargetActionInspection

type TargetLocator = internal.TargetLocator

type ReadTargetRequest = internal.ReadTargetRequest

type TargetPage = internal.TargetPage

type TargetContent = internal.TargetContent

const OperationObjectComment = internal.OperationObjectComment
const ResolutionResolved = internal.ResolutionResolved

var ErrReference = internal.ErrReference
