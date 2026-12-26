package uiapp

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/pagination"
)

const defaultListPageSize = 10

var listPageSizeOptions = []int{10, 20, 50, 100}

var zhPaginationLabels = pagination.Labels{
	Previous: "上一页",
	Next:     "下一页",
	Total:    "共",
	GoTo:     "跳至页码",
	PerPage:  "每页条数",
}

type versionedListCache[T any, K comparable] struct {
	ready   bool
	version uint64
	key     K
	items   []T
	title   string
}

func (c *versionedListCache[T, K]) IsValid(ver uint64, key K) bool {
	return c.ready && c.version == ver && c.key == key
}

func (c *versionedListCache[T, K]) Store(ver uint64, key K, items []T, title string) {
	c.ready = true
	c.version = ver
	c.key = key
	c.items = items
	c.title = title
}

func paginateSlice[T any](items []T, page, pageSize int) ([]T, int, int) {
	if pageSize <= 0 {
		pageSize = defaultListPageSize
	}
	totalPages := max((len(items)+pageSize-1)/pageSize, 1)
	if page < 1 {
		page = 1
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return nil, page, totalPages
	}
	end := min(start+pageSize, len(items))
	return items[start:end], page, totalPages
}

func renderPaginationFooter(label string, pager *pagination.State, total int, leftSummary ...string) {
	if total <= 0 {
		return
	}
	if pager.PageSize <= 0 {
		pager.PageSize = defaultListPageSize
	}
	prevSize := pager.PageSize
	prevPage := max(pager.Page, 1)
	summary := fmt.Sprintf("共 %d 条", total)
	if len(leftSummary) > 0 && leftSummary[0] != "" {
		summary = leftSummary[0]
	}

	ui.Row().
		FillWidth().
		PadX(settingRowPadX).
		PadY(10).
		Items(ui.Center).
		Gap(12).
		Children(func() {
			ui.Text(summary).FontSize(settingDescFontSize).Muted().Shrink(0)
			ui.Spacer()
			pagination.View(label, pager, pagination.Spec{
				Total:     total,
				ShowTotal: false,
				Labels:    zhPaginationLabels,
			})
			if ui.Select(
				&pager.PageSize,
				listPageSizeOptions,
				func(v int) string { return fmt.Sprintf("%d 条/页", v) },
			).Width(104).Label(label + "每页条数").Changed() {
				first := (prevPage - 1) * prevSize
				totalPages := max((total+pager.PageSize-1)/pager.PageSize, 1)
				pager.Page = min(first/pager.PageSize+1, totalPages)
			}
		})
}

func renderSuccessPill(label string) {
	theme := ui.PageTheme()
	bg := theme.Success
	if theme.Background.Red < 0.5 {
		bg.Alpha = 0.20
	} else {
		bg.Alpha = 0.12
	}
	ui.Row().
		PadX(9).
		PadY(2).
		Radius(gfx.RadiusFull).
		Background(bg).
		Items(ui.Center).
		Shrink(0).
		Children(func() {
			ui.Text(label).FontSize(theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(theme.Success)
		})
}
