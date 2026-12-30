package main

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

func formatHistoryPoint(h historyPoint) string {
	return fmt.Sprintf("%s · %.2f V", time.Unix(h.TS, 0).Format("01-02 15:04"), h.Volt)
}

func (a *app) historyCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("电压历史 · 近 24 小时（" + a.historySourceLabel() + "）").Style(cardTitle)
		// 固定读数行：悬停/按住图表时显示选中点详情，不会被手指或气泡挡住
		ui.Dynamic(func() {
			i := a.histSel.Get()
			hs := a.hist.Get()
			if i >= 0 && i < len(hs) {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text("选中：" + formatHistoryPoint(hs[i])).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.NoWrap(true)))
					ui.Button("清除选中").Style(s.Height(24), s.FontSize(11), s.Padding(0, 8)).OnClick(func() { a.histSel.Set(-1) })
				})
			} else {
				ui.Text("悬停或按住滑动，查看各点电压与时间").Style(small)
			}
		})

		ui.Dynamic(func() {
			hs := a.hist.Get()
			if len(hs) < 2 {
				ui.Text("历史数据不足").Style(small)
				return
			}
			lo, hi := hs[0].Volt, hs[0].Volt
			for _, p := range hs {
				if p.Volt < lo {
					lo = p.Volt
				}
				if p.Volt > hi {
					hi = p.Volt
				}
			}
			pad := (hi - lo) * 0.15
			if pad < 0.02 {
				pad = 0.02
			}
			y := chart.NewLinear(lo-pad, hi+pad).Nice(4)
			x := chart.NewTime(time.Unix(hs[0].TS, 0), time.Unix(hs[len(hs)-1].TS, 0))
			xs := make([]float32, len(hs))
			ys := make([]float32, len(hs))
			for i, p := range hs {
				xs[i] = x.At(time.Unix(p.TS, 0))
				ys[i] = y.At(p.Volt)
			}
			yt, xt := y.Ticks(4), x.Ticks(4)
			var touchPin bool
			chart.Plot(chart.Axes{Left: yt, Bottom: xt, Gap: 6}, func(area ui.Element) {
				// 鼠标悬停（OnPointerMove 无按键移动）+ 按住/手指拖动（OnPointer 捕获指针，不交给外层 ScrollView）双通道
				area.Focusable()
				area.OnPointerMove(func(x, _ float32) {
					if w := area.Bounds().W; w > 0 && len(hs) > 0 {
						a.histSel.Set(chart.Nearest(xs, x/w))
					}
				})
				area.OnHover(func(in bool) {
					if !in && !touchPin {
						a.histSel.Set(-1)
					}
				})
				area.OnPointer(func(ev ui.PointerEvent) {
					w := area.Bounds().W
					if w <= 0 || len(hs) == 0 || ev.Button != 0 {
						return
					}
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Pointer == ui.PointerTouch {
							touchPin = true
						}
						a.histSel.Set(chart.Nearest(xs, ev.X/w))
					case ui.PointerMove:
						// 按住拖动（鼠标按住拖或手指按住拖）：限制在 0~w 内找最近点
						x := ev.X
						if x < 0 {
							x = 0
						}
						if x > w {
							x = w
						}
						a.histSel.Set(chart.Nearest(xs, x/w))
					}
				})
				area.OnKey(func(k ui.KeyEvent) bool {
					if k.Mods != 0 || len(hs) == 0 {
						return false
					}
					cur := a.histSel.Peek()
					next := cur
					switch k.Key {
					case ui.KeyRight:
						if cur < 0 {
							next = 0
						} else {
							next = cur + 1
						}
					case ui.KeyLeft:
						if cur < 0 {
							next = len(hs) - 1
						} else {
							next = cur - 1
						}
					case ui.KeyHome:
						next = 0
					case ui.KeyEnd:
						next = len(hs) - 1
					case ui.KeyEscape:
						touchPin = false
						a.histSel.Set(-1)
						return true
					default:
						return false
					}
					if next < 0 {
						next = 0
					}
					if next >= len(hs) {
						next = len(hs) - 1
					}
					touchPin = true // 键盘/触摸选择不因鼠标移出而立刻丢失
					a.histSel.Set(next)
					return true
				})
				area.Label(func() string {
					if i := a.histSel.Get(); i >= 0 && i < len(hs) {
						return formatHistoryPoint(hs[i])
					}
					return a.historySourceLabel() + "电压历史（近 24 小时）"
				})
				area.Draw(func(p *ui.Painter, r ui.Rect) {
					t := p.Theme()
					for _, tick := range yt {
						p.Line(r.X, chart.Y(r, tick.At), r.X+r.W, chart.Y(r, tick.At), 1, t.Border)
					}
					p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), t.Accent.Alpha(0.12))
					p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, t.Accent)
				})

				// 十字参考线 + 高亮点 + 悬浮提示气泡（放在 area 内，Position Absolute 相对绘图区定位）
				ui.Dynamic(func() {
					i := a.histSel.Get()
					if i < 0 || i >= len(hs) {
						return
					}
					px, py := xs[i], ys[i]
					chart.RuleX(px, 1).Style(s.Background(s.Palette.Accent.Alpha(0.65)))
					chart.RuleY(py, 1).Style(s.Background(s.Palette.Accent.Alpha(0.4)))
					// 外层白圈底托 + 内层蓝点，压在曲线上也清晰
					chart.Point(px, py, 12, 12).Style(s.Radius(6), s.Background(s.Palette.Background))
					chart.Point(px, py, 8, 8).Style(s.Radius(4), s.Background(s.Palette.Accent))
					hAlign := s.Start
					if px > 0.58 {
						hAlign = s.End // 靠右边缘时气泡向左展开，不出绘图区
					}
					vAlign := s.End
					if py > 0.75 {
						vAlign = s.Start // 靠顶部时气泡向下展开，不压标题/越界
					}
					text := formatHistoryPoint(hs[i])
					chart.Anchor(px, py, hAlign, vAlign, func() {
						ui.Text(text).Style(
							s.NoWrap(true), s.Padding(4, 8), s.Radius(6),
							s.Background(s.Palette.Inverse), s.TextColor(s.Palette.InverseText),
							s.FontSize(12), s.FontWeight(s.Semibold), s.Margin(0, 4),
						)
					})
				})
			}).Style(s.Height(220)).Label(a.historySourceLabel() + "电压历史（近 24 小时）")
			ui.Text(fmt.Sprintf("%d 个点 · %.2f ~ %.2f V · 现在 %.2f V", len(hs), lo, hi, hs[len(hs)-1].Volt)).Style(small)
		})
	})
}

func (a *app) historySourceLabel() string {
	if b, ok := a.selectedDashBattery(); ok {
		switch b.Source {
		case "sczx":
			return "闪充智行"
		case "tailg":
			return "台铃"
		default:
			return "小哈"
		}
	}
	if a.snap.Get().XSource == "sczx" {
		return "闪充智行"
	}
	return "小哈"
}
