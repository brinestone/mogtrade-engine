package httppayloads

import ()

type PortfolioHoldingPayload struct {
	Symbol            string `json:"symbol"`
	Asset             string `json:"asset"`
	QuoteCurrency     string `json:"quoteCurrency"`
	Quantity          string `json:"quantity"`
	AverageCostBasis  string `json:"averageCostBasis"`
	TotalCostBasis    string `json:"totalCostBasis"`
	RealizedPnl       string `json:"realizedPnl"`
	CurrentPrice      string `json:"currentPrice"`
	CurrentValue      string `json:"currentValue"`
	UnrealizedPnl     string `json:"unrealizedPnl"`
	TotalPnl          string `json:"totalPnl"`
	ReturnPct         string `json:"returnPct"`
}