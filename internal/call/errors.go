package call

// Code is a stable failure category, independent of the transport status.
type Code string

const (
	InvalidRequest       Code = "invalid_request"
	Unauthenticated      Code = "unauthenticated"
	PermissionDenied     Code = "permission_denied"
	ToolNotFound         Code = "tool_not_found"
	RequestTooLarge      Code = "request_too_large"
	UnsupportedMediaType Code = "unsupported_media_type"
	InvalidArguments     Code = "invalid_arguments"
	InternalError        Code = "internal_error"
	UpstreamError        Code = "upstream_error"
	UpstreamTimeout      Code = "upstream_timeout"
)

func (c Code) Error() string { return string(c) }
