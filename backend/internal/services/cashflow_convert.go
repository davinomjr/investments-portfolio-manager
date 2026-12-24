package services

import (
	"context"
	"errors"
	"math/big"
	"strconv"
)

// cashflowConversion is a dollar row's reais amount in centavos, signed as its own amount. HasRate is false when no
// usable rate exists; the row then has no reais amount.
type cashflowConversion struct {
	Cents   int64
	HasRate bool
}

// errCashflowConvertRange is fixed text: the converted value never reaches an error message.
var errCashflowConvertRange = errors.New("converted amount out of range")

// cashflowConvertDollarRow converts a dollar amount to centavos with the rate of the row's day. The float is read
// through its shortest decimal text, so the arithmetic is exact and no float product is rounded.
func cashflowConvertDollarRow(ctx context.Context, q fxReader, row cashflowRow) (cashflowConversion, error) {
	rate, ok, err := fxRateFor(ctx, q, fxDollarCurrency, row.Date)
	if err != nil {
		return cashflowConversion{}, err
	}
	if !ok {
		return cashflowConversion{}, nil
	}
	amount, ok := new(big.Rat).SetString(strconv.FormatFloat(row.Amount, 'f', -1, 64))
	if !ok {
		return cashflowConversion{}, errCashflowConvertRange
	}
	buy, ok := new(big.Rat).SetString(rate.Buy)
	if !ok {
		return cashflowConversion{}, errFxInvalid
	}
	amount.Mul(amount, buy)
	amount.Mul(amount, big.NewRat(100, 1))
	cents, ok := cashflowRoundHalfAway(amount)
	if !ok {
		return cashflowConversion{}, errCashflowConvertRange
	}
	return cashflowConversion{Cents: cents, HasRate: true}, nil
}

// cashflowRoundHalfAway rounds x to the nearest integer, halves away from zero. ok is false when the result
// does not fit an int64.
func cashflowRoundHalfAway(x *big.Rat) (int64, bool) {
	num := new(big.Int).Abs(x.Num())
	den := x.Denom()
	// floor(|x| + 1/2) is floor((2·num + den) / (2·den)) for a non-negative x.
	num.Mul(num, big.NewInt(2)).Add(num, den)
	q := num.Quo(num, new(big.Int).Mul(den, big.NewInt(2)))
	if x.Sign() < 0 {
		q.Neg(q)
	}
	return q.Int64(), q.IsInt64()
}
