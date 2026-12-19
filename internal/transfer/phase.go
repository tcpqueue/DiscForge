package transfer

// Finalizing protects an indivisible operation, such as publishing the anchors.
// Maintenance requires explicit acknowledgement that only polling can stop.
type Phase uint8

const (
	Idle Phase = iota
	Reading
	Staging
	Exporting
	Verifying
	Writing
	Finalizing
	Maintenance
)
