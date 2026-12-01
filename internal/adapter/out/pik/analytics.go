package pik

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

// flexInt decodes JSON integers that the PIK API occasionally serializes as strings (e.g. "15" or 0).
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		unq = strings.TrimSpace(unq)
		if unq == "" {
			*f = 0
			return nil
		}
		n, err := strconv.Atoi(unq)
		if err != nil {
			fv, ferr := strconv.ParseFloat(unq, 64)
			if ferr != nil {
				return err
			}
			*f = flexInt(int(fv))
			return nil
		}
		*f = flexInt(n)
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		*f = flexInt(n)
		return nil
	}
	var fv float64
	if err := json.Unmarshal(b, &fv); err != nil {
		return err
	}
	*f = flexInt(int(fv))
	return nil
}

type analyticsSeriesDTO struct {
	Labels []string  `json:"labels"`
	Data   []flexInt `json:"data"`
}

func (s analyticsSeriesDTO) toBuckets() []domain.AnalyticsBucket {
	n := len(s.Labels)
	if len(s.Data) < n {
		n = len(s.Data)
	}
	if n == 0 {
		return nil
	}
	out := make([]domain.AnalyticsBucket, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, domain.AnalyticsBucket{
			Label: s.Labels[i],
			Count: int(s.Data[i]),
		})
	}
	return out
}

type listingAnalyticsDTO struct {
	Views []struct {
		Date      string  `json:"date"`
		Count     flexInt `json:"count"`
		Sponsored flexInt `json:"sponsored"`
	} `json:"views"`
	Platforms analyticsSeriesDTO `json:"platforms"`
	Sources   analyticsSeriesDTO `json:"sources"`
	Keywords  []struct {
		Keyword string  `json:"keyword"`
		Count   flexInt `json:"count"`
	} `json:"keywords"`
	Pages []struct {
		Page  flexInt `json:"page"`
		Count flexInt `json:"count"`
	} `json:"pages"`
	Live struct {
		Now   flexInt `json:"now"`
		Today flexInt `json:"today"`
	} `json:"live"`
}

type creditLogDTO struct {
	ID        int     `json:"id"`
	Type      string  `json:"type"`
	ListingID *int    `json:"listing_id"`
	Title     string  `json:"title"`
	Amount    float64 `json:"amount"`
	CreatedAt int64   `json:"created_at"`
}

type creditLogsResponseDTO struct {
	Data []creditLogDTO `json:"data"`
	Meta struct {
		CurrentPage int `json:"current_page"`
		LastPage    int `json:"last_page"`
		PerPage     int `json:"per_page"`
		Total       int `json:"total"`
	} `json:"meta"`
}

// ListingAnalytics implements port.PikAnalyticsGateway.
func (c *Client) ListingAnalytics(ctx context.Context, listingID int) (domain.ListingAnalytics, error) {
	if listingID <= 0 {
		return domain.ListingAnalytics{}, fmt.Errorf("listing_id must be positive")
	}
	endpoint := fmt.Sprintf("%s/listings/%d/analytics", c.baseURL(), listingID)
	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.ListingAnalytics{}, err
	}
	var dto listingAnalyticsDTO
	if err := json.Unmarshal(body, &dto); err != nil {
		return domain.ListingAnalytics{}, fmt.Errorf("error decoding listing analytics JSON: %w", err)
	}

	views := make([]domain.DailyViewPoint, 0, len(dto.Views))
	totalViews := 0
	totalSponsored := 0
	for _, v := range dto.Views {
		cnt := int(v.Count)
		sp := int(v.Sponsored)
		totalViews += cnt
		totalSponsored += sp
		views = append(views, domain.DailyViewPoint{
			Date:      v.Date,
			Count:     cnt,
			Sponsored: sp,
		})
	}

	keywords := make([]domain.AnalyticsKeyword, 0, len(dto.Keywords))
	for _, k := range dto.Keywords {
		keywords = append(keywords, domain.AnalyticsKeyword{
			Keyword: k.Keyword,
			Count:   int(k.Count),
		})
	}

	pages := make([]domain.AnalyticsPageHit, 0, len(dto.Pages))
	for _, p := range dto.Pages {
		pages = append(pages, domain.AnalyticsPageHit{
			Page:  int(p.Page),
			Count: int(p.Count),
		})
	}

	return domain.ListingAnalytics{
		SchemaVersion:       domain.SchemaVersion,
		ListingID:           listingID,
		TotalViews:          totalViews,
		TotalSponsoredViews: totalSponsored,
		Live: domain.LiveViewStats{
			Now:   int(dto.Live.Now),
			Today: int(dto.Live.Today),
		},
		Views:     views,
		Platforms: dto.Platforms.toBuckets(),
		Sources:   dto.Sources.toBuckets(),
		Keywords:  keywords,
		Pages:     pages,
	}, nil
}

// CreditTransactions implements port.PikAnalyticsGateway.
func (c *Client) CreditTransactions(ctx context.Context, page int) (domain.CreditTransactionsPage, error) {
	if page <= 0 {
		page = 1
	}
	endpoint := c.baseURL() + "/credit-logs?page=" + strconv.Itoa(page)
	body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, true, true)
	if err != nil {
		return domain.CreditTransactionsPage{}, err
	}
	var resp creditLogsResponseDTO
	if err := json.Unmarshal(body, &resp); err != nil {
		return domain.CreditTransactionsPage{}, fmt.Errorf("error decoding credit logs JSON: %w", err)
	}

	txs := make([]domain.CreditTransaction, 0, len(resp.Data))
	for _, item := range resp.Data {
		txs = append(txs, domain.CreditTransaction{
			ID:        item.ID,
			Type:      item.Type,
			ListingID: item.ListingID,
			Title:     item.Title,
			Amount:    item.Amount,
			CreatedAt: item.CreatedAt,
		})
	}

	currentPage := resp.Meta.CurrentPage
	if currentPage <= 0 {
		currentPage = page
	}
	lastPage := resp.Meta.LastPage
	if lastPage <= 0 {
		lastPage = currentPage
	}

	return domain.CreditTransactionsPage{
		SchemaVersion: domain.SchemaVersion,
		Transactions:  txs,
		Page:          currentPage,
		LastPage:      lastPage,
		PerPage:       resp.Meta.PerPage,
		Total:         resp.Meta.Total,
	}, nil
}
