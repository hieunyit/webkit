package audit

// SetVerifyPageSize lets tests force several verify pages with few events.
func SetVerifyPageSize(n int) { verifyPageSize = n }
