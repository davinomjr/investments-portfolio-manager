package services

// SetRatesBaseURL replaces the Central Bank host of the dollar rate fetch. Tests point it at a fake server so no
// request leaves the test process; production never calls it, so the default host stays.
func (s *Service) SetRatesBaseURL(base string) {
	s.fxBaseURL = base
}
