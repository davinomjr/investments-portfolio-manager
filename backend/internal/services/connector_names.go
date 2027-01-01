package services

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"investments-portfolio-manager/backend/internal/redact"
)

// connectorTickerMax is the longest ticker built from a name.
const connectorTickerMax = 40

// connectorUnnamed is the ticker of a holding of a built type that has no usable name.
const connectorUnnamed = "UNNAMED"

// connectorBuiltTypes are the asset types whose ticker the app builds from the name.
var connectorBuiltTypes = map[string]bool{"fund": true, connectorFixedIncomeType: true, "other": true}

// shownAsset is a stored asset with the ticker the investment tools show for it.
type shownAsset struct {
	assetType string
	ticker    string
}

// shownTickers maps each stored ticker to what the tools show. unnamed counts the assets
// labelled UNNAMED, so rows with no asset are numbered after them.
type shownTickers struct {
	byStored map[string]shownAsset
	unnamed  int
}

// tickerRow is a row a tool shows: its stored ticker and its own asset type.
type tickerRow struct {
	stored, assetType string
}

const assetNamesSQL = `
		SELECT a.ticker, a.asset_type, COALESCE(am.company_name, '')
		FROM assets a
		LEFT JOIN asset_metadata am ON am.asset_id = a.id
		ORDER BY a.id`

// readShownTickers reads every asset once, held or not, so every tool gives the same numbers.
func (s *Service) readShownTickers(ctx context.Context) (shownTickers, error) {
	rows, err := s.DB.QueryContext(ctx, assetNamesSQL)
	if err != nil {
		return shownTickers{}, fmt.Errorf("query assets: %w", err)
	}
	defer rows.Close()
	out := shownTickers{byStored: map[string]shownAsset{}}
	var built []redact.Named
	var fixed []string
	for rows.Next() {
		var ticker, assetType, name string
		if err := rows.Scan(&ticker, &assetType, &name); err != nil {
			return shownTickers{}, err
		}
		out.byStored[ticker] = shownAsset{assetType: assetType, ticker: ticker}
		if connectorBuiltTypes[assetType] {
			built = append(built, redact.Named{ID: ticker, Name: builtTicker(name)})
		} else {
			fixed = append(fixed, ticker)
		}
	}
	if err := rows.Err(); err != nil {
		return shownTickers{}, err
	}
	labels := redact.Number(built, fixed)
	for _, b := range built {
		out.byStored[b.ID] = shownAsset{assetType: out.byStored[b.ID].assetType, ticker: labels[b.ID]}
		if b.Name == connectorUnnamed {
			out.unnamed++
		}
	}
	return out, nil
}

// builtTicker is the name cleaned, reduced to letters and digits and cut. The stored
// ticker is never used for these types.
func builtTicker(name string) string {
	text := normalizeTickerText(redact.Name(name))
	if text == "" {
		return connectorUnnamed
	}
	return text[:min(len(text), connectorTickerMax)]
}

// shown returns the ticker to show for each row, in order. A row whose type is built and
// whose asset is missing, or not built, is numbered after the UNNAMED assets, in stored
// ticker order, and never shows its stored ticker.
func (st shownTickers) shown(rows []tickerRow) []string {
	out := make([]string, len(rows))
	var orphans []int
	for i, r := range rows {
		a, ok := st.byStored[r.stored]
		switch {
		case connectorBuiltTypes[r.assetType] && (!ok || !connectorBuiltTypes[a.assetType]):
			orphans = append(orphans, i)
		case ok:
			out[i] = a.ticker
		default:
			out[i] = r.stored
		}
	}
	slices.SortStableFunc(orphans, func(a, b int) int { return strings.Compare(rows[a].stored, rows[b].stored) })
	for k, i := range orphans {
		out[i] = fmt.Sprintf("%s (%d)", connectorUnnamed, st.unnamed+k+1)
	}
	return out
}
