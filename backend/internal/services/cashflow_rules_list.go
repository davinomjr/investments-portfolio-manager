package services

import (
	"context"
	"errors"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// ErrCashflowRuleNotFound is returned for a rule id that is not stored.
var ErrCashflowRuleNotFound = errors.New("rule not found")

// cashflowRuleStats is what the classifier says about one rule over every month.
type cashflowRuleStats struct {
	Count int
	Last  string
}

// CashflowRulesList returns the stored rules, newest first, with the classifier's counts, the owner
// categories and the import status.
func (s *Service) CashflowRulesList(ctx context.Context) (models.CashflowRulesList, error) {
	// Owner categories are read before the rules, and the in-use set after them. A rule saved in between then
	// shows up in the rules read and in the in-use set, so a category it names never looks unused.
	// Each read runs on its own, with no transaction.
	names, err := db.ListCashflowOwnerCategories(s.DB)
	if err != nil {
		return models.CashflowRulesList{}, err
	}
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowRulesList{}, err
	}
	inUse, err := db.CashflowCategoriesInUse(ctx, s.DB)
	if err != nil {
		return models.CashflowRulesList{}, err
	}
	classified := data.classifyAll()
	stats := cashflowRuleStatsByID(classified)
	facts := cashflowRuleFactsByID(data, classified)

	rules := make([]models.CashflowRuleView, 0, len(data.StoredRules))
	for _, st := range data.StoredRules {
		r := st.Stored
		view := models.CashflowRuleView{
			ID:          r.ID,
			Match:       r.Match,
			AccountType: r.AccountType,
			Direction:   r.Direction,
			Class:       r.Class,
			Category:    r.Category,
			MoveType:    r.MoveType,
			Revision:    r.Revision,
			Editable:    st.Editable,
		}
		if n := stats[r.ID]; n.Count > 0 {
			view.Count = n.Count
			last := n.Last
			view.LastMatchDate = &last
		}
		if f, ok := facts[r.ID]; ok {
			view.Facts = &f
		}
		if st.Problem != "" {
			problem := st.Problem
			view.InvalidReason = &problem
		}
		rules = append(rules, view)
	}

	categories := make([]models.CashflowOwnerCategory, 0, len(names))
	for _, name := range names {
		// A later seed release can add a name the owner already has. The seed provides that name, so it
		// is not listed as an owner category: the delete would only refuse it.
		seeded, err := db.CashflowSeedCategoryStored(ctx, s.DB, name)
		if err != nil {
			return models.CashflowRulesList{}, err
		}
		if seeded {
			continue
		}
		categories = append(categories, models.CashflowOwnerCategory{
			Name:  name,
			InUse: inUse[name],
		})
	}

	imported, err := db.CashflowRulesImported(ctx, s.DB)
	if err != nil {
		return models.CashflowRulesList{}, err
	}
	return models.CashflowRulesList{
		Rules:           rules,
		OwnerCategories: categories,
		Imported:        imported,
		RulesImport:     cashflowRulesImportStatus(s.CashflowRuleFailure),
	}, nil
}

// cashflowRuleStatsByID counts the rows each rule decides and the latest of their dates.
func cashflowRuleStatsByID(rows []cashflowClassified) map[string]cashflowRuleStats {
	out := make(map[string]cashflowRuleStats)
	for _, r := range rows {
		id := r.Result.RuleID
		if id == "" {
			continue
		}
		st := out[id]
		st.Count++
		if d := r.Input.Row.Date; d > st.Last {
			st.Last = d
		}
		out[id] = st
	}
	return out
}

// cashflowRuleStored reports whether a rule with this id is stored, whether or not it applies.
func cashflowRuleStored(d cashflowData, id string) bool {
	for _, st := range d.StoredRules {
		if st.Stored.ID == id {
			return true
		}
	}
	return false
}
