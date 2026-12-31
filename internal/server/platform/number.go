package platform

// Real converts an optional measure to PostgreSQL's real type.
func Real(v *float64) *float32 {
	if v == nil {
		return nil
	}
	f := float32(*v)
	return &f
}
