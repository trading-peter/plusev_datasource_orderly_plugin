package main

import (
	"encoding/json"
	"testing"

	acct "github.com/plusev-terminal/go-plugin-common/v2/datasrc/exchange/account"
	"github.com/trading-peter/plusev_datasource_orderly_plugin/orderly"
)

// These tests feed wire-shaped JSON through the real unmarshal path and the
// handler's mapping functions, so a wrong json tag fails here the way it
// failed live (2026-12-09: every order parsed as type "unknown" with zero
// executed quantity because the tags were order_type / executed_qty).
//
// The row shapes are modelled on what the live account returned that day; the
// BRACKET case is the documented shape and has not been seen live.

func mustUnmarshal(t *testing.T, raw string, into any) {
	t.Helper()

	if err := json.Unmarshal([]byte(raw), into); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}

func mapOrders(t *testing.T, raw string) []acct.Order {
	t.Helper()

	var resp orderly.OrdersResponse
	mustUnmarshal(t, raw, &resp)

	orders := make([]acct.Order, 0, len(resp.Data.Rows))
	for _, row := range resp.Data.Rows {
		orders = append(orders, mapOrderlyOrderRow(row))
	}

	return orders
}

func mapAlgo(t *testing.T, raw string) []acct.Order {
	t.Helper()

	var resp orderly.AlgoOrdersResponse
	mustUnmarshal(t, raw, &resp)

	orders := []acct.Order{}
	for _, row := range resp.Data.Rows {
		orders = appendOrderlyAlgoOrder(orders, row, "algo")
	}

	return orders
}

func TestNormalOrderRows(t *testing.T) {
	orders := mapOrders(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"order_id":27117958957,"symbol":"PERP_ETH_USDC","side":"BUY","type":"POST_ONLY","price":1427.17,"quantity":0.0075,"executed":0,"average_executed_price":0,"reduce_only":null,"status":"NEW","created_time":1796810000000,"updated_time":1796810000001,"client_order_id":null},
		{"order_id":27117958962,"symbol":"PERP_ETH_USDC","side":"BUY","type":"LIMIT","price":1425.73,"quantity":0.0075,"executed":0,"average_executed_price":0,"reduce_only":false,"status":"NEW","client_order_id":null},
		{"order_id":27117951888,"symbol":"PERP_ETH_USDC","side":"SELL","type":"MARKET","price":0,"quantity":0.0082,"executed":0.0082,"average_executed_price":1434.16,"reduce_only":true,"status":"FILLED"},
		{"order_id":3,"symbol":"PERP_ETH_USDC","side":"BUY","type":"IOC","price":1430,"quantity":1,"executed":0,"status":"CANCELLED"},
		{"order_id":4,"symbol":"PERP_ETH_USDC","side":"BUY","type":"FOK","price":1430,"quantity":1,"executed":0,"status":"CANCELLED"},
		{"order_id":5,"symbol":"PERP_ETH_USDC","side":"SELL","type":"CLOSE_POSITION","price":0,"quantity":1,"executed":1,"status":"FILLED"}
	]}}`)

	if len(orders) != 6 {
		t.Fatalf("want 6 orders, got %d", len(orders))
	}

	postOnly, limit, market, ioc, fok, closePos := orders[0], orders[1], orders[2], orders[3], orders[4], orders[5]

	// POST_ONLY is a limit order whose time-in-force the venue encodes in the type.
	if postOnly.Type != acct.OrderTypeLimit || postOnly.TimeInForce != acct.TimeInForcePostOnly || !postOnly.PostOnly {
		t.Errorf("POST_ONLY: type=%q tif=%q postOnly=%v", postOnly.Type, postOnly.TimeInForce, postOnly.PostOnly)
	}

	if postOnly.Price != "1427.17" || postOnly.Quantity != "0.0075" || postOnly.OrderID != "27117958957" {
		t.Errorf("POST_ONLY fields: %+v", postOnly)
	}

	if limit.Type != acct.OrderTypeLimit || limit.TimeInForce != "" || limit.PostOnly {
		t.Errorf("LIMIT: type=%q tif=%q postOnly=%v", limit.Type, limit.TimeInForce, limit.PostOnly)
	}

	if ioc.Type != acct.OrderTypeLimit || ioc.TimeInForce != acct.TimeInForceIOC {
		t.Errorf("IOC: type=%q tif=%q", ioc.Type, ioc.TimeInForce)
	}

	if fok.Type != acct.OrderTypeLimit || fok.TimeInForce != acct.TimeInForceFOK {
		t.Errorf("FOK: type=%q tif=%q", fok.Type, fok.TimeInForce)
	}

	// The live regression: a FILLED market order read type unknown, executed 0.
	if market.Type != acct.OrderTypeMarket || market.Status != acct.OrderStatusFilled {
		t.Errorf("MARKET: type=%q status=%q", market.Type, market.Status)
	}

	if market.ExecutedQuantity != "0.0082" || market.RemainingQuantity != "0" {
		t.Errorf("MARKET executed/remaining: %q / %q", market.ExecutedQuantity, market.RemainingQuantity)
	}

	// Absent prices are "", never "0"; the average price is first-class.
	if market.Price != "" {
		t.Errorf("MARKET price: want empty, got %q", market.Price)
	}

	if market.AveragePrice != "1434.16" || !market.ReduceOnly {
		t.Errorf("MARKET avg/reduceOnly: %q / %v", market.AveragePrice, market.ReduceOnly)
	}

	if limit.AveragePrice != "" {
		t.Errorf("unfilled LIMIT average price: want empty, got %q", limit.AveragePrice)
	}

	// A venue type without a contract equivalent is unknown, native kept aside.
	if closePos.Type != acct.OrderTypeUnknown || closePos.Extra["native_type"] != "close_position" {
		t.Errorf("CLOSE_POSITION: type=%q native=%v", closePos.Type, closePos.Extra["native_type"])
	}
}

func TestExecutedFilledSpellings(t *testing.T) {
	cases := map[string]float64{
		`{"executed":3}`:                3,
		`{"executed_quantity":2.5}`:     2.5,
		`{"total_executed_quantity":1}`: 1,
		`{"executed":0,"quantity":9}`:   0,
		`{"executed":4,"executed_quantity":4,"total_executed_quantity":4}`: 4,
	}

	for raw, want := range cases {
		var row orderly.OrderRow
		mustUnmarshal(t, raw, &row)

		if got := row.ExecutedFilled(); got != want {
			t.Errorf("%s: got %v, want %v", raw, got, want)
		}
	}
}

// The SL/TP legs GLF places: a POSITIONAL_TP_SL envelope with TAKE_PROFIT and
// STOP_LOSS children (shape as returned live on 2026-12-09, ids from the ETH
// test trade). The envelope must not surface as an order of its own; the legs
// must carry the trigger in TriggerPrice and no placeholder prices.
func TestPositionalTPSLLegs(t *testing.T) {
	orders := mapAlgo(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"algo_order_id":71332511,"root_algo_order_id":71332511,"parent_algo_order_id":0,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"POSITIONAL_TP_SL","algo_status":"NEW","quantity":0,"trigger_price":0,"is_triggered":false,"is_activated":true,"reduce_only":true,"order_tag":"glf_11_1796809860000",
		 "child_orders":[
			{"algo_order_id":71332512,"root_algo_order_id":71332511,"parent_algo_order_id":71332511,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"TAKE_PROFIT","algo_status":"NEW","type":"CLOSE_POSITION","quantity":0,"price":0,"trigger_price":1446.39,"trigger_price_type":"MARK_PRICE","is_triggered":false,"is_activated":true,"reduce_only":true,"order_tag":"glf_11_1796809860000"},
			{"algo_order_id":71332513,"root_algo_order_id":71332511,"parent_algo_order_id":71332511,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"STOP_LOSS","algo_status":"NEW","type":"CLOSE_POSITION","quantity":0,"price":0,"trigger_price":1429.17,"trigger_price_type":"MARK_PRICE","is_triggered":false,"is_activated":true,"reduce_only":true,"order_tag":"glf_11_1796809860000"}
		 ]}
	]}}`)

	if len(orders) != 2 {
		t.Fatalf("want the 2 legs only (envelope suppressed), got %d: %+v", len(orders), orders)
	}

	tp, sl := orders[0], orders[1]

	if tp.Type != acct.OrderTypeTakeProfit || sl.Type != acct.OrderTypeStop {
		t.Errorf("leg types: tp=%q sl=%q", tp.Type, sl.Type)
	}

	if tp.TriggerPrice != "1446.39" || sl.TriggerPrice != "1429.17" {
		t.Errorf("trigger prices: tp=%q sl=%q", tp.TriggerPrice, sl.TriggerPrice)
	}

	// Market-triggered legs carry no limit price.
	if tp.Price != "" || sl.Price != "" {
		t.Errorf("leg Price must be empty (trigger lives in TriggerPrice): tp=%q sl=%q", tp.Price, sl.Price)
	}

	if tp.TriggerSource != acct.TriggerSourceMark || !tp.ReduceOnly || !sl.ReduceOnly {
		t.Errorf("leg source/reduceOnly: %q %v %v", tp.TriggerSource, tp.ReduceOnly, sl.ReduceOnly)
	}

	if tp.AveragePrice != "" {
		t.Errorf("untriggered leg average price: want empty, got %q", tp.AveragePrice)
	}

	if tp.OrderID != "71332512" || tp.Extra["order_category"] != "algo_child" || tp.Extra["parent_algo_order_id"] != "71332511" {
		t.Errorf("leg ids/category: %v %v %v", tp.OrderID, tp.Extra["order_category"], tp.Extra["parent_algo_order_id"])
	}

	if tp.Extra["algo_type"] != "take_profit" || sl.Extra["algo_type"] != "stop" || tp.Components["base_type"] != "close_position" {
		t.Errorf("leg labels: %v %v %v", tp.Extra["algo_type"], sl.Extra["algo_type"], tp.Components["base_type"])
	}
}

func TestAlgoStopLimitKeepsLimitPrice(t *testing.T) {
	orders := mapAlgo(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"algo_order_id":9,"root_algo_order_id":9,"parent_algo_order_id":0,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"STOP","algo_status":"NEW","type":"LIMIT","quantity":1,"price":1400,"trigger_price":1410,"trigger_price_type":"LAST_PRICE","is_activated":true}
	]}}`)

	if len(orders) != 1 {
		t.Fatalf("want 1 order, got %d", len(orders))
	}

	o := orders[0]

	if o.Type != acct.OrderTypeStop || o.Price != "1400" || o.TriggerPrice != "1410" || o.TriggerSource != acct.TriggerSourceLast {
		t.Errorf("stop-limit: type=%q price=%q trigger=%q source=%q", o.Type, o.Price, o.TriggerPrice, o.TriggerSource)
	}

	if o.Quantity != "1" || o.RemainingQuantity != "1" {
		t.Errorf("quantities: %q / %q", o.Quantity, o.RemainingQuantity)
	}
}

// Unchanged behaviour, pinned so a later edit cannot regress it silently.
func TestAlgoEnvelopeAndActivationRules(t *testing.T) {
	// TP_SL envelope with children: legs only.
	tpsl := mapAlgo(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"algo_order_id":1,"root_algo_order_id":1,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"TP_SL","algo_status":"NEW","quantity":1,"is_activated":true,
		 "child_orders":[
			{"algo_order_id":2,"root_algo_order_id":1,"parent_algo_order_id":1,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"TAKE_PROFIT","algo_status":"NEW","type":"MARKET","quantity":1,"trigger_price":1500,"is_activated":true}
		 ]}
	]}}`)

	if len(tpsl) != 1 || tpsl[0].Type != acct.OrderTypeTakeProfit {
		t.Fatalf("TP_SL envelope: want 1 take_profit leg, got %+v", tpsl)
	}

	// An envelope without children is not suppressed; its type is still a
	// contract value.
	bare := mapAlgo(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"algo_order_id":7,"root_algo_order_id":7,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"POSITIONAL_TP_SL","algo_status":"NEW","is_activated":true}
	]}}`)

	if len(bare) != 1 || bare[0].Type != acct.OrderTypeUnknown || bare[0].Extra["algo_type"] != "positional_tp_sl" {
		t.Fatalf("childless envelope: %+v", bare)
	}

	// Not-activated rows are dropped (the live API sends is_activated:true).
	inactive := mapAlgo(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"algo_order_id":8,"root_algo_order_id":8,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"STOP","algo_status":"NEW","type":"MARKET","quantity":1,"trigger_price":1,"is_activated":false}
	]}}`)

	if len(inactive) != 0 {
		t.Fatalf("inactive row must be dropped, got %+v", inactive)
	}
}

// Documented shape (not seen live): BRACKET root carries the entry order and a
// POSITIONAL_TP_SL child, whose own children are the legs.
func TestBracketTree(t *testing.T) {
	orders := mapAlgo(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"algo_order_id":100,"root_algo_order_id":100,"parent_algo_order_id":0,"symbol":"PERP_ETH_USDC","side":"BUY","algo_type":"BRACKET","algo_status":"NEW","type":"LIMIT","quantity":0.01,"price":1430,"is_activated":true,
		 "child_orders":[
			{"algo_order_id":101,"root_algo_order_id":100,"parent_algo_order_id":100,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"POSITIONAL_TP_SL","algo_status":"NEW","is_activated":true,
			 "child_orders":[
				{"algo_order_id":102,"root_algo_order_id":100,"parent_algo_order_id":101,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"TAKE_PROFIT","type":"CLOSE_POSITION","trigger_price":1450,"is_activated":true},
				{"algo_order_id":103,"root_algo_order_id":100,"parent_algo_order_id":101,"symbol":"PERP_ETH_USDC","side":"SELL","algo_type":"STOP_LOSS","type":"CLOSE_POSITION","trigger_price":1420,"is_activated":true}
			 ]}
		 ]}
	]}}`)

	if len(orders) != 3 {
		t.Fatalf("want entry + 2 legs, got %d: %+v", len(orders), orders)
	}

	entry, tp, sl := orders[0], orders[1], orders[2]

	if entry.Type != acct.OrderTypeLimit || entry.Price != "1430" || entry.TriggerPrice != "" {
		t.Errorf("bracket entry: type=%q price=%q trigger=%q", entry.Type, entry.Price, entry.TriggerPrice)
	}

	if tp.Type != acct.OrderTypeTakeProfit || sl.Type != acct.OrderTypeStop {
		t.Errorf("bracket legs: tp=%q sl=%q", tp.Type, sl.Type)
	}
}

// Live numbers from 2026-12-09: the SOL short (position_qty -15.38) and the
// flat BTC / ETH rows Orderly keeps returning after a close.
func TestPositionsOpenOnlyAbsoluteQuantity(t *testing.T) {
	var resp orderly.PositionsResponse

	mustUnmarshal(t, `{"success":true,"timestamp":1,"data":{"rows":[
		{"symbol":"PERP_BTC_USDC","position_qty":0,"average_open_price":0,"mark_price":48208.3,"unsettled_pnl":-0.008645,"leverage":10},
		{"symbol":"PERP_SOL_USDC","position_qty":-15.38,"average_open_price":60.339,"mark_price":60.206,"est_liq_price":63.16405132,"unsettled_pnl":1.332253,"leverage":100},
		{"symbol":"PERP_ETH_USDC","position_qty":0.0082,"average_open_price":1434.14,"mark_price":1434.16,"unsettled_pnl":-0.006892,"leverage":10},
		{"symbol":"PERP_DOGE_USDC","position_qty":0,"average_open_price":0,"mark_price":0.1,"leverage":10}
	]}}`, &resp)

	positions := mapOrderlyPositions(resp.Data.Rows)

	if len(positions) != 2 {
		t.Fatalf("flat rows must be skipped: want 2 open positions, got %d: %+v", len(positions), positions)
	}

	sol, eth := positions[0], positions[1]

	if sol.Symbol != "PERP_SOL_USDC" || sol.Side != "short" || sol.Quantity != "15.38" {
		t.Errorf("short: symbol=%q side=%q quantity=%q (want absolute 15.38)", sol.Symbol, sol.Side, sol.Quantity)
	}

	// Same estimate the pre-fix build reported live for this position.
	if sol.UnrealizedPnL != "2.04553999999993" {
		t.Errorf("short unrealized pnl: %q", sol.UnrealizedPnL)
	}

	if eth.Side != "long" || eth.Quantity != "0.0082" || eth.EntryPrice != "1434.14" || eth.Leverage != 10 {
		t.Errorf("long: %+v", eth)
	}
}
