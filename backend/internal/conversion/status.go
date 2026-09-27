package conversion

const (
	Pending   = "pending"
	Approved  = "approved"
	Rejected  = "rejected"
	Hold      = "hold"
	Cancelled = "cancelled"
	Paid      = "paid"
)

func CanTransition(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case Pending:
		return to == Approved || to == Rejected || to == Hold || to == Cancelled
	case Hold:
		return to == Approved || to == Rejected || to == Cancelled || to == Pending
	case Approved:
		return to == Paid || to == Cancelled
	default:
		return false
	}
}

func Payable(status string) bool {
	return status == Approved
}

func Frozen(status string) bool {
	return status == Approved || status == Paid || status == Cancelled || status == Rejected
}
