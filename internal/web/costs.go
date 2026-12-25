package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/cost"
	"github.com/marein/dev-cockpit/internal/cost/price"
	"github.com/marein/dev-cockpit/internal/settings"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// SetCosts hands the server the cost books and the price list they price
// with. A server without them answers as if nothing was booked.
func (s *Server) SetCosts(costs *cost.Service, prices *price.Book) {
	s.costs, s.prices = costs, prices
}

// CostZone is the zone the cost books cut days and months in: where the
// user said they sit, else this server's own.
func CostZone(store *settings.Store) *time.Location {
	name, _ := AssistantTimezone(store)
	if loc, err := assistant.LoadZone(name); err == nil {
		return loc
	}
	return time.Local
}

func (s *Server) costZone() *time.Location { return CostZone(s.settings) }

func (s *Server) costQuery(c *gin.Context) (render.CostState, cost.Report) {
	now := time.Now().In(s.costZone())
	state := render.ParseCostState(c.Request.URL.Query(), now)
	if s.costs == nil {
		return state, cost.Report{Now: now}
	}
	return state, s.costs.Query(now.Location(), state.Span(now))
}

func (s *Server) costBoard(c *gin.Context) render.CostBoard {
	state, r := s.costQuery(c)
	var splits render.CostSplits
	if s.costs != nil {
		span := state.Span(r.Now)
		split := func(by cost.Dimension, f cost.Filter) []cost.Bucket {
			span.By, span.Filter = by, f
			return s.costs.Query(r.Now.Location(), span).Buckets
		}
		splits.Projects = split(cost.ByProject, cost.Filter{Area: cost.AreaProjects})
		splits.Assistants = split(cost.BySession, cost.Filter{Area: cost.AreaAssistants})
		splits.Triggers = split(cost.BySession, cost.Filter{Area: cost.AreaTriggers})
		splits.Models = split(cost.ByModel, cost.Filter{})
		splits.Coders = split(cost.BySession, cost.Filter{Kind: cost.KindCoder})
	}
	return render.NewCostBoard(r, splits, state, s.priceStatus())
}

func (s *Server) costStatus() render.CostStatus {
	now := time.Now().In(s.costZone())
	if s.costs == nil {
		return render.NewCostStatus(cost.Report{Now: now})
	}
	return render.NewCostStatus(s.costs.Query(now.Location(), cost.Span{From: cost.DayStart(now)}))
}

// CostsAnswer is what /costs answers a local caller, cost-show reads it.
func CostsAnswer(period render.CostPeriod, report cost.Report) gin.H {
	from, to := period.Days()
	return gin.H{
		"period":     period.Label,
		"from":       from,
		"to":         to,
		"today":      report.Today,
		"week":       report.Week,
		"month":      report.Month,
		"total":      report.Total,
		"areas":      report.Areas,
		"projects":   namedShares(report.Projects),
		"assistants": namedShares(report.Assistants),
		"triggers":   namedShares(report.Triggers),
		"models":     namedShares(report.Models),
		"unpriced":   report.Unpriced,
	}
}

func namedShares(shares []cost.Share) []gin.H {
	names := make([]gin.H, 0, len(shares))
	for _, s := range shares {
		names = append(names, gin.H{"name": s.Project + s.Name + s.Model, "usd": s.USD})
	}
	return names
}

// handleCosts renders the cost page, and answers a local caller the numbers
// as JSON.
func (s *Server) handleCosts(c *gin.Context) {
	if wantsJSON(c.Request) {
		s.answerCosts(c)
		return
	}
	c.HTML(http.StatusOK, "costs.gohtml", render.CostsData{
		Page:  s.page(c, "Costs", "costs"),
		Board: s.costBoard(c),
	})
}

func (s *Server) answerCosts(c *gin.Context) {
	now := time.Now().In(s.costZone())
	period, err := render.ParseCostPeriod(c.Request.URL.Query(), now)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	report := cost.Report{Now: now}
	if s.costs != nil {
		report = s.costs.Query(now.Location(), cost.Span{From: period.From, To: period.To})
	}
	c.JSON(http.StatusOK, CostsAnswer(period, report))
}

func (s *Server) handleCostsBoard(c *gin.Context) {
	c.HTML(http.StatusOK, "costs_board.gohtml", s.costBoard(c))
}

func (s *Server) handleCostStatus(c *gin.Context) {
	c.HTML(http.StatusOK, "cost_status.gohtml", render.Page{Cost: s.costStatus()})
}

func (s *Server) priceStatus() string {
	if s.prices == nil {
		return ""
	}
	return render.CostPrices(s.prices.Status(), s.costZone())
}

// handleSettingsCosts shows the refresh switch and where the prices stand.
func (s *Server) handleSettingsCosts(c *gin.Context) {
	status := price.Status{Enabled: s.settings.Get(price.RefreshSettingKey) != "off"}
	if s.prices != nil {
		status = s.prices.Status()
	}
	var rates []cost.ModelRate
	if s.costs != nil {
		rates = s.costs.ModelRates()
	}
	data := render.NewSettingsCosts(status, rates, cost.Retention(s.settings.Get(cost.RetentionSettingKey)), time.Now().In(s.costZone()))
	table := price.Snapshot()
	if s.prices != nil {
		table = s.prices.Table()
	}
	data.OllamaPrices = render.NewOllamaPrices(table[price.Ollama])
	data.Page = s.page(c, "Settings", "settings")
	data.SettingsNav = s.settingsNav("costs")
	c.HTML(http.StatusOK, "settings_costs.gohtml", data)
}

// handleSettingsCostsSave stores the switch as "on" or "off", so a later
// default flip cannot turn a refresh back on that somebody switched off.
// The months are stored as given, refused below the minimum.
func (s *Server) handleSettingsCostsSave(c *gin.Context) {
	months, err := strconv.Atoi(strings.TrimSpace(c.PostForm("retention")))
	if err != nil || months < cost.MinRetention || months > cost.MaxRetention {
		s.redirectWithAnchoredFlash(c, "/settings/costs", "settings-costs", "", fmt.Sprintf("Keep %d to %d months.", cost.MinRetention, cost.MaxRetention))
		return
	}
	value := "off"
	if c.PostForm("price_refresh") == "on" {
		value = "on"
	}
	s.settings.Set(price.RefreshSettingKey, value)
	s.settings.Set(cost.RetentionSettingKey, strconv.Itoa(months))
	s.redirectWithAnchoredFlash(c, "/settings/costs", "settings-costs", "Settings saved.", "")
}
