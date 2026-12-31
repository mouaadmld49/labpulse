import { LineChart } from "echarts/charts";
import { GridComponent, TooltipComponent } from "echarts/components";
import { connect, init, use as register, type EChartsType } from "echarts/core";
import { SVGRenderer } from "echarts/renderers";
import { useEffect, useRef, useSyncExternalStore } from "react";
import type { HistoryPoint } from "../../lib/api";

register([LineChart, GridComponent, TooltipComponent, SVGRenderer]);

export type Measure = "cpu" | "ram" | "temperature";

function watchTheme(notify: () => void) {
  const observer = new MutationObserver(notify);
  observer.observe(document.documentElement, { attributeFilter: ["data-theme"] });
  return () => observer.disconnect();
}

/** One measure over time: the average as a line, minimum to maximum as a band.
 * The three charts of a page share one pointer. */
export default function HistoryChart({
  points,
  measure,
  label,
  axisTime,
  describe,
}: {
  points: HistoryPoint[];
  measure: Measure;
  label: string;
  axisTime: (at: number) => string;
  describe: (point: HistoryPoint) => { value: string; range: string; time: string } | null;
}) {
  const box = useRef<HTMLDivElement>(null);
  const chart = useRef<EChartsType | null>(null);
  // Read at the moment of drawing, so that a live update of the page does not
  // redraw the chart under the pointer.
  const latest = useRef(describe);
  useEffect(() => {
    latest.current = describe;
  });
  const theme = useSyncExternalStore(watchTheme, () => document.documentElement.dataset.theme);

  useEffect(() => {
    if (!box.current) return;
    const instance = init(box.current, null, { renderer: "svg" });
    chart.current = instance;
    instance.group = "history";
    connect("history");
    const observer = new ResizeObserver(() => instance.resize());
    observer.observe(box.current);
    return () => {
      observer.disconnect();
      instance.dispose();
      chart.current = null;
    };
  }, []);

  useEffect(() => {
    const style = getComputedStyle(document.documentElement);
    const color = (name: string) => style.getPropertyValue(`--${name}`).trim();
    const font = { fontFamily: getComputedStyle(document.body).fontFamily };
    const at = (p: HistoryPoint) => Date.parse(p.at);
    chart.current?.setOption(
      {
        animation: false,
        grid: { top: 10, bottom: 24, left: 40, right: 14 },
        xAxis: {
          type: "time",
          axisLine: { lineStyle: { color: color("control") } },
          axisTick: { show: false },
          axisLabel: { ...font, color: color("muted"), hideOverlap: true, formatter: axisTime },
        },
        yAxis: {
          type: "value",
          min: measure === "temperature" ? 20 : 0,
          max: 100,
          interval: measure === "temperature" ? 40 : 50,
          axisLabel: { ...font, color: color("muted") },
          splitLine: { lineStyle: { color: color("line") } },
        },
        tooltip: {
          trigger: "axis",
          confine: true,
          axisPointer: { type: "line", lineStyle: { color: color("control") } },
          backgroundColor: color("surface"),
          borderColor: color("line"),
          textStyle: { ...font, color: color("ink") },
          // A DOM node: no text is ever read as HTML.
          formatter: (items: { dataIndex: number }[]) => {
            const point = points[items[0]?.dataIndex ?? -1];
            const text = point && latest.current(point);
            if (!text) return "";
            const node = document.createElement("div");
            node.dir = document.documentElement.dir;
            for (const [content, css] of [
              [text.value, "font-weight:600;font-size:1.1em"],
              [text.range, ""],
              [text.time, `color:${color("muted")}`],
            ] as const) {
              const line = document.createElement("div");
              line.textContent = content;
              line.style.cssText = css;
              node.append(line);
            }
            return node;
          },
        },
        series: [
          {
            type: "line",
            stack: "band",
            silent: true,
            symbol: "none",
            lineStyle: { opacity: 0 },
            data: points.map((p) => [at(p), p[measure].min]),
          },
          {
            type: "line",
            stack: "band",
            silent: true,
            symbol: "none",
            lineStyle: { opacity: 0 },
            areaStyle: { color: color("accent"), opacity: 0.18 },
            data: points.map((p) => {
              const { min, max } = p[measure];
              return [at(p), min === null || max === null ? null : max - min];
            }),
          },
          {
            type: "line",
            // A single measure between two gaps would be invisible without a dot.
            showSymbol: true,
            symbol: "circle",
            symbolSize: (_: unknown, { dataIndex }: { dataIndex: number }) =>
              points[dataIndex - 1]?.[measure].avg == null &&
              points[dataIndex + 1]?.[measure].avg == null
                ? 6
                : 0,
            lineStyle: { width: 2, color: color("accent") },
            itemStyle: { color: color("accent") },
            data: points.map((p) => [at(p), p[measure].avg]),
          },
        ],
      },
      { notMerge: true },
    );
  }, [points, measure, axisTime, theme]);

  // Time runs from left to right in both languages.
  return <div ref={box} dir="ltr" role="img" aria-label={label} className="h-40 w-full" />;
}
