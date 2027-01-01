package main

import (
	"fmt"
	"math"
	"time"

	ex "github.com/plusev-terminal/go-plugin-common/v2/datasrc/exchange"
	acct "github.com/plusev-terminal/go-plugin-common/v2/datasrc/exchange/account"
	"github.com/plusev-terminal/go-plugin-common/v2/plugin"
	"github.com/trading-peter/plusev_datasource_orderly_plugin/orderly"
)

// mapOrderlyPositions normalizes /v1/positions rows into open positions.
// Orderly returns a row for every symbol the account ever traded, flat ones
// included (position_qty 0); a flat row is not an open position and is
// skipped, so a closed position reads as absent — the same as on every other
// venue. position_qty is signed (negative = short); the contract's Quantity
// is absolute and Side carries the direction.
func mapOrderlyPositions(rows []orderly.PositionRow) []acct.Position {
	positions := make([]acct.Position, 0, len(rows))

	for _, row := range rows {
		if row.PositionQty == 0 {
			continue
		}

		side := "long"
		if row.PositionQty < 0 {
			side = "short"
		}

		estPnL := ""
		if row.MarkPrice != 0 && row.AverageOpenPrice != 0 {
			estPnL = fmt.Sprintf("%.15g", (row.MarkPrice-row.AverageOpenPrice)*row.PositionQty)
		}

		positions = append(positions, acct.Position{
			Symbol:           row.Symbol,
			Side:             side,
			Quantity:         fmt.Sprintf("%.15g", math.Abs(row.PositionQty)),
			EntryPrice:       fmt.Sprintf("%.15g", row.AverageOpenPrice),
			MarkPrice:        fmt.Sprintf("%.15g", row.MarkPrice),
			UnrealizedPnL:    estPnL,
			UnsettledPnL:     fmt.Sprintf("%.15g", row.UnsettledPnl),
			LiquidationPrice: fmt.Sprintf("%.15g", row.EstLiqPrice),
			Leverage:         int(row.Leverage),
			IsIsolated:       false,
			Components: map[string]string{
				"pnl_24h":                  fmt.Sprintf("%.15g", row.Pnl24H),
				"fee_24h":                  fmt.Sprintf("%.15g", row.Fee24H),
				"cost_position":            fmt.Sprintf("%.15g", row.CostPosition),
				"settle_price":             fmt.Sprintf("%.15g", row.SettlePrice),
				"pending_long_qty":         fmt.Sprintf("%.15g", row.PendingLongQty),
				"pending_short_qty":        fmt.Sprintf("%.15g", row.PendingShortQty),
				"imr":                      fmt.Sprintf("%.15g", row.Imr),
				"mmr":                      fmt.Sprintf("%.15g", row.Mmr),
				"imr_withdraw_orders":      fmt.Sprintf("%.15g", row.IMRWithdrawOrders),
				"mmr_with_orders":          fmt.Sprintf("%.15g", row.MMRWithOrders),
				"last_sum_unitary_funding": fmt.Sprintf("%.15g", row.LastSumUnitaryFunding),
			},
			Extra: map[string]any{
				"timestamp":    row.Timestamp,
				"updated_time": row.UpdatedTime,
				"seq":          row.Seq,
			},
		})
	}

	return positions
}

func (p *OrderlyPlugin) handleGetPositions(params map[string]any) plugin.Response {
	if p.client == nil {
		return plugin.ErrorResponseMsg("client not initialized")
	}

	parsed := ex.GetPositionsParamsFromMap(params)
	if len(parsed.Scopes) > 0 {
		wantsFutures := false
		for _, s := range parsed.Scopes {
			if s == acct.ScopeFutures {
				wantsFutures = true
				break
			}
		}
		if !wantsFutures {
			return plugin.SuccessResponse(acct.PositionsResponse{
				FetchedAt: time.Now(),
				Scopes:    map[acct.ScopeType]acct.PositionScope{},
				Extra:     map[string]any{"note": "scopes filter excluded futures"},
			})
		}
	}

	posResp, err := p.client.GetAllPositions()
	if err != nil {
		return plugin.ErrorResponse(err)
	}

	fetchedAt := time.Now()
	if posResp.Timestamp > 0 {
		fetchedAt = time.UnixMilli(posResp.Timestamp)
	}

	scope := acct.PositionScope{
		Positions: mapOrderlyPositions(posResp.Data.Rows),
		Extra:     map[string]any{},
	}

	resp := acct.PositionsResponse{
		FetchedAt: fetchedAt,
		Scopes: map[acct.ScopeType]acct.PositionScope{
			acct.ScopeFutures: scope,
		},
		Extra: map[string]any{},
	}

	return plugin.SuccessResponse(resp, time.Second*3)
}
