package main

import (
	"fmt"
	"strings"
	"time"

	ex "github.com/plusev-terminal/go-plugin-common/v2/datasrc/exchange"
	acct "github.com/plusev-terminal/go-plugin-common/v2/datasrc/exchange/account"
	"github.com/plusev-terminal/go-plugin-common/v2/plugin"
	"github.com/trading-peter/plusev_datasource_orderly_plugin/orderly"
)

func normalizeOrderlySide(side string) acct.OrderSide {
	s := strings.ToUpper(strings.TrimSpace(side))
	switch s {
	case "BUY", "BID", "LONG":
		return acct.OrderSideBuy
	case "SELL", "ASK", "SHORT":
		return acct.OrderSideSell
	case "":
		return acct.OrderSideUnknown
	default:
		return acct.OrderSide(strings.ToLower(s))
	}
}

// orderlyToken upper-cases a venue enum and unifies its separators so
// "tp-sl", "TP SL" and "TP_SL" compare equal.
func orderlyToken(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "_")

	return strings.ReplaceAll(s, "-", "_")
}

// normalizeOrderlyType maps an Orderly order/algo type onto the contract's
// OrderType. Only contract constants come out: venue types without a
// contract equivalent (CLOSE_POSITION, BRACKET, TP_SL envelopes, ...) are
// OrderTypeUnknown — callers keep the native string in Components/Extra.
//
// POST_ONLY, IOC and FOK are limit orders whose time-in-force the venue
// encodes in the type; orderlyTimeInForce carries that part.
func normalizeOrderlyType(orderType string) acct.OrderType {
	switch orderlyToken(orderType) {
	case "LIMIT", "POST_ONLY", "IOC", "FOK":
		return acct.OrderTypeLimit
	case "MARKET":
		return acct.OrderTypeMarket
	case "STOP", "STOP_LOSS":
		return acct.OrderTypeStop
	case "STOP_LIMIT":
		return acct.OrderTypeStopLimit
	case "STOP_MARKET":
		return acct.OrderTypeStopMarket
	case "TAKE_PROFIT", "TP":
		return acct.OrderTypeTakeProfit
	case "TAKE_PROFIT_LIMIT":
		return acct.OrderTypeTakeProfitLimit
	case "TAKE_PROFIT_MARKET":
		return acct.OrderTypeTakeProfitMarket
	case "TRAILING_STOP":
		return acct.OrderTypeTrailingStop
	default:
		return acct.OrderTypeUnknown
	}
}

// nativeOrderlyType is the venue's own type string, lower-cased, for the
// Components/Extra bags ("unknown" when the venue sent none).
func nativeOrderlyType(raw string) string {
	t := strings.ToLower(orderlyToken(raw))
	if t == "" {
		return "unknown"
	}

	return t
}

// orderlyTimeInForce returns the time-in-force an Orderly order type encodes
// (POST_ONLY / IOC / FOK); empty for every other type.
func orderlyTimeInForce(orderType string) acct.TimeInForce {
	switch orderlyToken(orderType) {
	case "POST_ONLY":
		return acct.TimeInForcePostOnly
	case "IOC":
		return acct.TimeInForceIOC
	case "FOK":
		return acct.TimeInForceFOK
	default:
		return ""
	}
}

// isOrderlyTPSL reports whether the algo order is a TP/SL envelope. The
// envelope itself is not an order — its TAKE_PROFIT / STOP_LOSS children are.
func isOrderlyTPSL(orderType string) bool {
	switch orderlyToken(orderType) {
	case "TP_SL", "TPSL", "POSITIONAL_TP_SL", "POSITIONAL_TPSL":
		return true
	default:
		return false
	}
}

func normalizeOrderlyStatus(status string) acct.OrderStatus {
	s := strings.ToUpper(strings.TrimSpace(status))
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	switch s {
	case "NEW":
		return acct.OrderStatusNew
	case "PARTIAL_FILLED", "PARTIALLY_FILLED":
		return acct.OrderStatusPartiallyFilled
	case "FILLED":
		return acct.OrderStatusFilled
	case "CANCELED", "CANCELLED":
		return acct.OrderStatusCanceled
	case "REJECTED":
		return acct.OrderStatusRejected
	case "EXPIRED":
		return acct.OrderStatusExpired
	case "INCOMPLETE":
		return acct.OrderStatusIncomplete
	case "COMPLETED":
		return acct.OrderStatusCompleted
	case "":
		return acct.OrderStatusUnknown
	default:
		return acct.OrderStatus(strings.ToLower(s))
	}
}

// normalizeOrderlyTriggerSource maps Orderly's trigger_price_type onto the
// contract's TriggerSource; empty stays empty (venue default).
func normalizeOrderlyTriggerSource(t string) acct.TriggerSource {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "MARK_PRICE":
		return acct.TriggerSourceMark
	case "LAST_PRICE":
		return acct.TriggerSourceLast
	default:
		return ""
	}
}

// optionalOrderlyPrice formats a venue price for the normalized shape: Orderly
// sends 0 for "no price" (market orders, trigger-less envelopes), and the
// contract wants "" there, never "0".
func optionalOrderlyPrice(v float64) string {
	return acct.OptionalPrice(fmt.Sprintf("%.15g", v))
}

// mapOrderlyOrderRow normalizes one /v1/orders row.
func mapOrderlyOrderRow(o orderly.OrderRow) acct.Order {
	executed := o.ExecutedFilled()
	tif := orderlyTimeInForce(o.Type)

	order := acct.Order{
		OrderID:           string(o.OrderID),
		ClientOrderID:     o.ClientOrderID,
		Symbol:            o.Symbol,
		Side:              normalizeOrderlySide(o.Side),
		Type:              normalizeOrderlyType(o.Type),
		Status:            normalizeOrderlyStatus(o.Status),
		Price:             optionalOrderlyPrice(o.Price),
		Quantity:          fmt.Sprintf("%.15g", o.Quantity),
		ExecutedQuantity:  fmt.Sprintf("%.15g", executed),
		RemainingQuantity: fmt.Sprintf("%.15g", o.Quantity-executed),
		AveragePrice:      optionalOrderlyPrice(o.AverageExecutedPrice),
		TimeInForce:       tif,
		PostOnly:          tif == acct.TimeInForcePostOnly,
		ReduceOnly:        o.ReduceOnly,
		Components:        map[string]string{},
		Extra: map[string]any{
			"order_category": "normal",
			"native_type":    nativeOrderlyType(o.Type),
		},
	}

	if o.CreatedTime > 0 {
		order.CreatedAt = time.UnixMilli(o.CreatedTime)
	}

	if o.UpdatedTime > 0 {
		order.UpdatedAt = time.UnixMilli(o.UpdatedTime)
	}

	return order
}

// mapOrderlyAlgoRow normalizes one algo row (a stop, or a TAKE_PROFIT /
// STOP_LOSS leg). Price is the limit price only — the trigger lives in
// TriggerPrice, and an absent price is "".
func mapOrderlyAlgoRow(a orderly.AlgoOrderRow, category string) acct.Order {
	executed := a.ExecutedQuantity

	if executed == 0 {
		executed = a.TotalExecutedQuantity
	}

	algoType := normalizeOrderlyType(a.AlgoType)
	baseType := normalizeOrderlyType(a.Type)
	orderType := baseType

	algoTypeLabel := nativeOrderlyType(a.AlgoType)

	if algoType != acct.OrderTypeUnknown {
		orderType = algoType
		algoTypeLabel = string(algoType)
	}

	status := a.AlgoStatus

	if strings.TrimSpace(status) == "" {
		status = a.Status
	}

	order := acct.Order{
		OrderID:           string(a.AlgoOrderID),
		Symbol:            a.Symbol,
		Side:              normalizeOrderlySide(a.Side),
		Type:              orderType,
		Status:            normalizeOrderlyStatus(status),
		Price:             optionalOrderlyPrice(a.Price),
		Quantity:          fmt.Sprintf("%.15g", a.Quantity),
		ExecutedQuantity:  fmt.Sprintf("%.15g", executed),
		RemainingQuantity: fmt.Sprintf("%.15g", a.Quantity-executed),
		AveragePrice:      optionalOrderlyPrice(a.AverageExecutedPrice),
		ReduceOnly:        a.ReduceOnly,
		TriggerPrice:      optionalOrderlyPrice(a.TriggerPrice),
		TriggerSource:     normalizeOrderlyTriggerSource(a.TriggerPriceType),
		Components: map[string]string{
			"trigger_status":          a.TriggerStatus,
			"trigger_time":            fmt.Sprintf("%d", a.TriggerTime),
			"total_fee":               fmt.Sprintf("%.15g", a.TotalFee),
			"realized_pnl":            fmt.Sprintf("%.15g", a.RealizedPnl),
			"total_executed_quantity": fmt.Sprintf("%.15g", a.TotalExecutedQuantity),
			"visible_quantity":        fmt.Sprintf("%.15g", a.VisibleQuantity),
			"base_type":               nativeOrderlyType(a.Type),
		},
		Extra: map[string]any{
			"order_category":         category,
			"algo_type":              algoTypeLabel,
			"is_triggered":           a.IsTriggered,
			"is_activated":           a.IsActivated,
			"root_algo_order_id":     string(a.RootAlgoOrderID),
			"parent_algo_order_id":   string(a.ParentAlgoOrderID),
			"root_algo_order_status": a.RootAlgoOrderStatus,
			"order_tag":              a.OrderTag,
			"fee_asset":              a.FeeAsset,
		},
	}

	if a.CreatedTime > 0 {
		order.CreatedAt = time.UnixMilli(a.CreatedTime)
	}

	if a.UpdatedTime > 0 {
		order.UpdatedAt = time.UnixMilli(a.UpdatedTime)
	}

	return order
}

// appendOrderlyAlgoOrder flattens one algo tree into orders: activated rows
// only, TP/SL envelopes that carry children are dropped (their legs are the
// orders), children are appended recursively.
func appendOrderlyAlgoOrder(orders []acct.Order, a orderly.AlgoOrderRow, category string) []acct.Order {
	if !a.IsActivated {
		return orders
	}

	isEnvelope := (isOrderlyTPSL(a.AlgoType) || isOrderlyTPSL(a.Type)) && len(a.ChildOrders) > 0

	if !isEnvelope {
		orders = append(orders, mapOrderlyAlgoRow(a, category))
	}

	for _, child := range a.ChildOrders {
		orders = appendOrderlyAlgoOrder(orders, child, "algo_child")
	}

	return orders
}

func (p *OrderlyPlugin) handleGetOrders(params map[string]any) plugin.Response {
	if p.client == nil {
		return plugin.ErrorResponseMsg("client not initialized")
	}

	parsed := ex.GetOrdersParamsFromMap(params)
	openOnly := parsed.OpenOnly

	// Fetch both normal orders and algo orders (stop-loss, TP/SL, etc)
	ordersResp, err := p.client.GetOrders(openOnly)
	if err != nil {
		return plugin.ErrorResponse(err)
	}

	algoOrdersResp, algoErr := p.client.GetAlgoOrders(openOnly)
	if algoErr != nil {
		// Log but don't fail; some accounts may not have algo orders enabled
		// or the endpoint may fail independently
		log.ErrorWithData("Failed to fetch algo orders", map[string]any{"error": algoErr})
	}

	fetchedAt := time.Now()
	if ordersResp.Timestamp > 0 {
		fetchedAt = time.UnixMilli(ordersResp.Timestamp)
	}

	if algoOrdersResp.Timestamp > 0 && algoOrdersResp.Timestamp > ordersResp.Timestamp {
		fetchedAt = time.UnixMilli(algoOrdersResp.Timestamp)
	}

	// Merge normal + algo orders into a single response list
	orders := make([]acct.Order, 0, len(ordersResp.Data.Rows)+len(algoOrdersResp.Data.Rows))

	for _, o := range ordersResp.Data.Rows {
		orders = append(orders, mapOrderlyOrderRow(o))
	}

	for _, a := range algoOrdersResp.Data.Rows {
		orders = appendOrderlyAlgoOrder(orders, a, "algo")
	}

	respExtra := map[string]any{}
	if algoErr != nil {
		respExtra["algo_error"] = algoErr.Error()
	}

	resp := acct.OrdersResponse{
		FetchedAt: fetchedAt,
		Scopes: map[acct.ScopeType]acct.OrderScope{
			acct.ScopeFutures: {
				Orders: orders,
				Extra:  map[string]any{},
			},
		},
		Extra: respExtra,
	}

	// Small cache like other account-ish endpoints.
	return plugin.SuccessResponse(resp, time.Second*3)
}

// Ensure we reference ex package so go mod keeps it; also helps grep discoverability.
var _ = ex.CMD_GET_MARKETS
