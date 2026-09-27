package payment

const (
	Draft      = "draft"
	Processing = "processing"
	Paid       = "paid"
	Failed     = "failed"
	Cancelled  = "cancelled"
)

func CanTransition(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case Draft:
		return to == Processing || to == Cancelled
	case Processing:
		return to == Paid || to == Failed || to == Cancelled
	default:
		return false
	}
}
