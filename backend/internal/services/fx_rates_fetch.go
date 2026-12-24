package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

const (
	defaultPTAXBaseURL = "https://olinda.bcb.gov.br"
	fxDollarCurrency   = "USD"
	// fxDayLayout is the day form used in the database and in the rates.
	fxDayLayout = "2006-01-02"
	// ptaxDateLayout is the MM-DD-YYYY form the Central Bank's OData query takes.
	ptaxDateLayout = "01-02-2006"
	// fxRowLookbackDays matches the lookup window in fxRateFor.
	fxRowLookbackDays = 7
	fxMaxReplyBytes   = 1 << 20
)

// fxRatesTimeout bounds one Central Bank request. A variable so a test can make it short.
var fxRatesTimeout = 15 * time.Second

// errFxFetch is fixed text: a request error can carry the URL, which has only dates, but no caller shows it.
var errFxFetch = errors.New("exchange rate fetch failed")

// refreshDollarRates fetches the days the dollar rows of non-BRL accounts
// need, from fxRowLookbackDays before the first such row to today (BRT).
// Without such a row it makes no request. It fetches only days after the last
// covered one, or from the start when the start is before the covered range.
func (s *Service) refreshDollarRates(ctx context.Context) error {
	var first sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT MIN(t.date) FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		WHERE t.currency = ? AND a.currency NOT IN ('', 'BRL')`, fxDollarCurrency).Scan(&first); err != nil {
		return errFxFetch
	}
	if !first.Valid || first.String == "" {
		return nil
	}
	firstRow, err := time.Parse(fxDayLayout, first.String)
	if err != nil {
		return errFxFetch
	}
	today := s.pluggyNow().In(snapshotLocation).Format(fxDayLayout)
	start := firstRow.AddDate(0, 0, -fxRowLookbackDays).Format(fxDayLayout)

	from := start
	cov, covered, err := readFxCoverage(ctx, s.DB, fxDollarCurrency)
	if err != nil {
		return errFxFetch
	}
	if covered && start >= cov.FirstDay {
		last, err := time.Parse(fxDayLayout, cov.LastDay)
		if err != nil {
			return errFxFetch
		}
		from = last.AddDate(0, 0, 1).Format(fxDayLayout)
	}
	if from > today {
		return nil
	}

	client := &http.Client{Timeout: fxRatesTimeout}
	rates, err := s.fetchPTAXBuyRates(ctx, client, from, today)
	if err != nil {
		return errFxFetch
	}
	if err := s.storeFxRates(ctx, fxDollarCurrency, from, rates); err != nil {
		return errFxFetch
	}
	return nil
}

// fetchPTAXBuyRates asks the Central Bank's PTAX OData service for the dollar
// buy rates between two BRT days. The request carries only the dates and the
// response format. Each rate keeps the decimal text the service sent.
func (s *Service) fetchPTAXBuyRates(ctx context.Context, client *http.Client, fromDay, toDay string) ([]fxRate, error) {
	from, err := time.Parse(fxDayLayout, fromDay)
	if err != nil {
		return nil, errFxFetch
	}
	to, err := time.Parse(fxDayLayout, toDay)
	if err != nil {
		return nil, errFxFetch
	}
	base := defaultPTAXBaseURL
	if s.fxBaseURL != "" {
		base = s.fxBaseURL
	}
	endpoint := base + "/olinda/servico/PTAX/versao/v1/odata/CotacaoDolarPeriodo(dataInicial=@dataInicial,dataFinalCotacao=@dataFinalCotacao)" +
		"?@dataInicial='" + from.Format(ptaxDateLayout) + "'&@dataFinalCotacao='" + to.Format(ptaxDateLayout) +
		"'&$format=json&$select=cotacaoCompra,dataHoraCotacao"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errFxFetch
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errFxFetch
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errFxFetch
	}
	var body struct {
		Value []struct {
			CotacaoCompra   json.Number `json:"cotacaoCompra"`
			DataHoraCotacao string      `json:"dataHoraCotacao"`
		} `json:"value"`
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, fxMaxReplyBytes))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		return nil, errFxFetch
	}
	rates := make([]fxRate, 0, len(body.Value))
	for _, v := range body.Value {
		when, err := time.Parse("2006-01-02 15:04:05", v.DataHoraCotacao)
		if err != nil {
			return nil, errFxFetch
		}
		day := when.Format(fxDayLayout)
		// A rate outside the requested days refuses the whole reply, so none of it is stored.
		if day < fromDay || day > toDay {
			return nil, errFxFetch
		}
		rates = append(rates, fxRate{Date: day, Buy: v.CotacaoCompra.String()})
	}
	return rates, nil
}
