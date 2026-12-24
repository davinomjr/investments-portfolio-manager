package services

// providerItemHeld is the provider item id when the provider account is configured and its item is listed,
// else "". A held item is out of every figure until a later step makes it active.
func (s *Service) providerItemHeld() string {
	id := s.Config.Cashflow.ProviderItemID
	if id == "" {
		return ""
	}
	for _, listed := range s.Config.PluggyItemIDs {
		if listed == id {
			return id
		}
	}
	return ""
}

// providerNotListed reports a configured provider account whose item is not in the connected items. The feature is off.
func (s *Service) providerNotListed() bool {
	return s.Config.Cashflow.ProviderItemID != "" && s.providerItemHeld() == ""
}

// positionItemIDs are the connected items the positions sync reads. The provider item is skipped whenever its id is
// configured, so its connection cannot block the Brazilian positions.
func (s *Service) positionItemIDs() []string {
	skip := s.Config.Cashflow.ProviderItemID
	if skip == "" {
		return s.Config.PluggyItemIDs
	}
	out := make([]string, 0, len(s.Config.PluggyItemIDs))
	for _, id := range s.Config.PluggyItemIDs {
		if id != skip {
			out = append(out, id)
		}
	}
	return out
}
