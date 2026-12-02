package spec

// Stable error codes of the service system. They are carried by *errs.Error
// values returned from the facade; see internal/service/README.md for the
// HTTP status each one maps to.
const (
	CodeNameRequired     = "service.name_required"
	CodeNotFound         = "service.not_found"
	CodeBusy             = "service.busy"
	CodeClosed           = "service.closed"
	CodeCanceled         = "service.canceled"
	CodeStartFailed      = "service.start_failed"
	CodeStopFailed       = "service.stop_failed"
	CodeScanFailed       = "service.scan_failed"
	CodeChecksumMismatch = "service.checksum_mismatch"
	CodeUnpackedDisabled = "service.unpacked_disabled"
	CodePackageInvalid   = "service.package_invalid"
	CodeIdentityMismatch = "service.identity_mismatch"
	CodeInvalidOwner     = "service.invalid_owner"
	CodeParamsInvalid    = "service.params_invalid"

	CodeRouteInvalid  = "route.invalid"
	CodeRouteConflict = "route.conflict"
	CodeRouteReserved = "route.reserved"
	CodeRouteNotFound = "route.not_found"

	CodeTransportInvalid  = "transport.invalid"
	CodeTransportConflict = "transport.conflict"
	CodeTransportInUse    = "transport.in_use"
	CodeTransportNotFound = "transport.not_found"
)
