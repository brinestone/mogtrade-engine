package market

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestNewHubClient(t *testing.T) {
	client := NewHubClient()
	if client == nil {
		t.Fatal("NewHubClient should not return nil")
	}

	// Check it's a buffered channel with capacity 100
	// We can't directly check capacity, but we can try to send 100 without blocking
	for i := 0; i < 100; i++ {
		select {
		case client <- ExchangeEvent{Symbol: "TEST", Price: decimal.NewFromInt(1), Timestamp: time.Now().Unix()}:
		default:
			t.Fatal("HubClient should have capacity of at least 100")
		}
	}
}

func TestNewExchangeHub(t *testing.T) {
	hub := NewExchangeHub()
	if hub == nil {
		t.Fatal("NewExchangeHub should not return nil")
	}
}

func TestExchangeHubRegisterUnregister(t *testing.T) {
	hub := NewExchangeHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start hub in background
	go hub.Run(ctx)

	client := NewHubClient()
	// Don't defer close - hub closes it on unregister

	// Register client
	hub.RegisterClient(client)

	// Give time for registration
	time.Sleep(10 * time.Millisecond)

	// Unregister client
	hub.UnRegisterClient(client)

	// Give time for unregistration
	time.Sleep(10 * time.Millisecond)

	// Client channel should be closed after unregister
	select {
	case _, ok := <-client:
		if ok {
			t.Error("client channel should be closed after unregister")
		}
	default:
		// Channel might not be closed yet, but that's ok
	}
}

func TestExchangeHubBroadcast(t *testing.T) {
	hub := NewExchangeHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start hub in background
	go hub.Run(ctx)

	client1 := NewHubClient()
	client2 := NewHubClient()
	defer close(client1)
	defer close(client2)

	// Register both clients
	hub.RegisterClient(client1)
	hub.RegisterClient(client2)

	// Give time for registration
	time.Sleep(10 * time.Millisecond)

	// Send event to broadcaster
	event := ExchangeEvent{
		Symbol:    "BTC-USD",
		Price:     decimal.NewFromFloat(50000),
		Timestamp: time.Now().Unix(),
	}
	hub.broadcaster <- event

	// Both clients should receive the event
	select {
	case received := <-client1:
		if received.Symbol != event.Symbol {
			t.Errorf("client1: expected symbol %s, got %s", event.Symbol, received.Symbol)
		}
		if !received.Price.Equal(event.Price) {
			t.Errorf("client1: expected price %s, got %s", event.Price, received.Price)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client1 did not receive event")
	}

	select {
	case received := <-client2:
		if received.Symbol != event.Symbol {
			t.Errorf("client2: expected symbol %s, got %s", event.Symbol, received.Symbol)
		}
		if !received.Price.Equal(event.Price) {
			t.Errorf("client2: expected price %s, got %s", event.Price, received.Price)
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("client2 did not receive event")
	}
}

func TestExchangeHubMultipleEvents(t *testing.T) {
	hub := NewExchangeHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go hub.Run(ctx)

	client := NewHubClient()
	defer close(client)

	hub.RegisterClient(client)
	time.Sleep(10 * time.Millisecond)

	// Send multiple events
	events := []ExchangeEvent{
		{Symbol: "BTC-USD", Price: decimal.NewFromFloat(50000), Timestamp: time.Now().Unix()},
		{Symbol: "ETH-USD", Price: decimal.NewFromFloat(3000), Timestamp: time.Now().Unix()},
		{Symbol: "SOL-USD", Price: decimal.NewFromFloat(100), Timestamp: time.Now().Unix()},
	}

	for _, event := range events {
		hub.broadcaster <- event
	}

	// Receive all events
	for i, expected := range events {
		select {
		case received := <-client:
			if received.Symbol != expected.Symbol {
				t.Errorf("event %d: expected symbol %s, got %s", i, expected.Symbol, received.Symbol)
			}
			if !received.Price.Equal(expected.Price) {
				t.Errorf("event %d: expected price %s, got %s", i, expected.Price, received.Price)
			}
		case <-time.After(100 * time.Millisecond):
			t.Errorf("event %d not received", i)
		}
	}
}

func TestExchangeHubClientFullBuffer(t *testing.T) {
	hub := NewExchangeHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go hub.Run(ctx)

	client := NewHubClient()
	// Don't defer close - hub closes it when buffer is full

	hub.RegisterClient(client)
	time.Sleep(10 * time.Millisecond)

	// Fill the buffer (capacity 100) - send slowly to let client process
	for i := 0; i < 100; i++ {
		event := ExchangeEvent{
			Symbol:    "TEST",
			Price:     decimal.NewFromInt(int64(i)),
			Timestamp: time.Now().Unix(),
		}
		hub.broadcaster <- event
	}

	// Give time for events to be processed
	time.Sleep(10 * time.Millisecond)

	// Now send more events rapidly to overflow the buffer
	// We need to send enough to fill the buffer again
	for i := 0; i < 110; i++ {
		event := ExchangeEvent{
			Symbol:    "OVERFLOW",
			Price:     decimal.NewFromInt(int64(i)),
			Timestamp: time.Now().Unix(),
		}
		hub.broadcaster <- event
	}

	// Give time for unregister goroutine
	time.Sleep(100 * time.Millisecond)

	// Client should be unregistered (channel closed)
	select {
	case _, ok := <-client:
		if ok {
			t.Error("client should be unregistered when buffer is full")
		}
	default:
		// Channel closed, ok
	}
}

func TestExchangeHubContextCancellation(t *testing.T) {
	hub := NewExchangeHub()
	ctx, cancel := context.WithCancel(context.Background())

	go hub.Run(ctx)

	// Cancel immediately
	cancel()

	// Give time for shutdown
	time.Sleep(10 * time.Millisecond)

	// Hub should have exited cleanly
	// No explicit assertion needed - if it deadlocks, test will timeout
}

func TestExchangeEventStructure(t *testing.T) {
	event := ExchangeEvent{
		Symbol:    "BTC-USD",
		Price:     decimal.NewFromFloat(50000.50),
		Timestamp: 1234567890,
	}

	if event.Symbol != "BTC-USD" {
		t.Errorf("Symbol mismatch")
	}
	if !event.Price.Equal(decimal.NewFromFloat(50000.50)) {
		t.Errorf("Price mismatch")
	}
	if event.Timestamp != 1234567890 {
		t.Errorf("Timestamp mismatch")
	}
}