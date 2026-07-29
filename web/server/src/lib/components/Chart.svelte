<script lang="ts">
    interface SeriesItem {
        label: string;
        value: number;
        secondaryValue?: number;
        color?: string;
    }

    interface Props {
        type?: 'area' | 'donut' | 'bar';
        title: string;
        subtitle?: string;
        data: SeriesItem[];
        height?: number;
    }

    let {
        type = 'area',
        title,
        subtitle,
        data = [],
        height = 260
    }: Props = $props();

    let hoveredIndex = $state<number | null>(null);

    // Derived calculations for Area/Line Chart
    let maxAreaValue = $derived.by(() => {
        if (!data || data.length === 0) return 100;
        return Math.max(...data.map(d => Math.max(d.value, d.secondaryValue || 0))) * 1.15;
    });

    let areaPoints = $derived.by(() => {
        if (!data || data.length === 0) return { line1: '', area1: '', line2: '', points1: [], points2: [] };
        const svgWidth = 600;
        const svgHeight = height - 60;
        const stepX = svgWidth / Math.max(data.length - 1, 1);

        const pts1 = data.map((d, i) => ({
            x: i * stepX,
            y: svgHeight - (d.value / maxAreaValue) * svgHeight + 20,
            val: d.value,
            label: d.label
        }));

        const pts2 = data.map((d, i) => ({
            x: i * stepX,
            y: svgHeight - ((d.secondaryValue || 0) / maxAreaValue) * svgHeight + 20,
            val: d.secondaryValue || 0,
            label: d.label
        }));

        const line1 = pts1.map((p, i) => `${i === 0 ? 'M' : 'L'} ${p.x} ${p.y}`).join(' ');
        const area1 = `${line1} L ${pts1[pts1.length - 1].x} ${svgHeight + 20} L 0 ${svgHeight + 20} Z`;

        const line2 = pts2.map((p, i) => `${i === 0 ? 'M' : 'L'} ${p.x} ${p.y}`).join(' ');

        return { line1, area1, line2, points1: pts1, points2: pts2 };
    });

    // Derived calculations for Donut Chart
    let donutTotal = $derived(data.reduce((acc, curr) => acc + curr.value, 0));

    let donutSlices = $derived.by(() => {
        let accumulatedAngle = 0;
        const defaultColors = ['#3b82f6', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#06b6d4'];

        return data.map((item, idx) => {
            const percentage = donutTotal > 0 ? item.value / donutTotal : 0;
            const angle = percentage * 360;
            const startAngle = accumulatedAngle;
            accumulatedAngle += angle;

            // Arc stroke calculation for r=60
            const circumference = 2 * Math.PI * 60;
            const strokeDasharray = `${percentage * circumference} ${circumference}`;
            const strokeDashoffset = -((startAngle / 360) * circumference);

            return {
                label: item.label,
                value: item.value,
                percentage: (percentage * 100).toFixed(1),
                color: item.color || defaultColors[idx % defaultColors.length],
                strokeDasharray,
                strokeDashoffset
            };
        });
    });

    // Derived calculations for Bar Chart
    let maxBarValue = $derived.by(() => {
        if (!data || data.length === 0) return 100;
        return Math.max(...data.map(d => Math.abs(d.value))) * 1.15;
    });
</script>

<div class="chart-card">
    <div class="chart-header">
        <div>
            <h3 class="chart-title">{title}</h3>
            {#if subtitle}
                <p class="chart-subtitle">{subtitle}</p>
            {/if}
        </div>
        {#if type === 'area'}
            <div class="chart-legend">
                <span class="legend-item"><span class="legend-dot revenue"></span> Revenue</span>
                <span class="legend-item"><span class="legend-dot expense"></span> Expense</span>
            </div>
        {/if}
    </div>

    <div class="chart-body" style="height: {height}px;">
        {#if type === 'area'}
            <svg viewBox="0 0 600 {height - 20}" class="svg-canvas" preserveAspectRatio="none">
                <defs>
                    <linearGradient id="areaGradient" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stop-color="#10b981" stop-opacity="0.25"/>
                        <stop offset="100%" stop-color="#10b981" stop-opacity="0.0"/>
                    </linearGradient>
                </defs>

                <!-- Grid lines -->
                {#each [0.25, 0.5, 0.75] as ratio}
                    <line
                        x1="0"
                        y1="{(height - 60) * ratio + 20}"
                        x2="600"
                        y2="{(height - 60) * ratio + 20}"
                        stroke="var(--border-color)"
                        stroke-dasharray="4 4"
                        stroke-opacity="0.6"
                    />
                {/each}

                <!-- Area Fill & Lines -->
                <path d={areaPoints.area1} fill="url(#areaGradient)"/>
                <path d={areaPoints.line1} fill="none" stroke="var(--chart-revenue)" stroke-width="3" stroke-linecap="round"/>
                <path d={areaPoints.line2} fill="none" stroke="var(--chart-expense)" stroke-width="2.5" stroke-dasharray="5 5" stroke-linecap="round"/>

                <!-- Interactive Data Points -->
                {#each areaPoints.points1 as pt, i}
                    <circle
                        cx={pt.x}
                        cy={pt.y}
                        r={hoveredIndex === i ? '6' : '4'}
                        fill="var(--bg-surface)"
                        stroke="var(--chart-revenue)"
                        stroke-width="2.5"
                        class="chart-node"
                        onmouseenter={() => hoveredIndex = i}
                        onmouseleave={() => hoveredIndex = null}
                    />
                {/each}
            </svg>

            <!-- X Axis Labels -->
            <div class="x-axis">
                {#each data as item}
                    <span class="x-label">{item.label}</span>
                {/each}
            </div>

        {:else if type === 'donut'}
            <div class="donut-wrapper">
                <svg viewBox="0 0 160 160" width="160" height="160" class="donut-svg">
                    {#each donutSlices as slice, i}
                        <circle
                            cx="80"
                            cy="80"
                            r="60"
                            fill="none"
                            stroke={slice.color}
                            stroke-width="18"
                            stroke-dasharray={slice.strokeDasharray}
                            stroke-dashoffset={slice.strokeDashoffset}
                            transform="rotate(-90 80 80)"
                            class="donut-segment {hoveredIndex === i ? 'hovered' : ''}"
                            onmouseenter={() => hoveredIndex = i}
                            onmouseleave={() => hoveredIndex = null}
                        />
                    {/each}
                    <text x="80" y="74" text-anchor="middle" font-size="12" fill="var(--text-muted)" font-weight="500">Total</text>
                    <text x="80" y="94" text-anchor="middle" font-size="14" fill="var(--text-main)" font-weight="700" font-family="var(--font-mono)">
                        ₹ {(donutTotal / 100000).toFixed(1)}L
                    </text>
                </svg>

                <div class="donut-legend">
                    {#each donutSlices as slice, i}
                        <div
                            class="donut-legend-row {hoveredIndex === i ? 'active' : ''}"
                            onmouseenter={() => hoveredIndex = i}
                            onmouseleave={() => hoveredIndex = null}
                            role="presentation"
                        >
                            <span class="color-swatch" style="background-color: {slice.color};"></span>
                            <span class="slice-label">{slice.label}</span>
                            <span class="slice-val font-mono">₹ {(slice.value / 1000).toFixed(0)}k ({slice.percentage}%)</span>
                        </div>
                    {/each}
                </div>
            </div>

        {:else if type === 'bar'}
            <div class="bar-chart-wrapper">
                {#each data as item, i}
                    <div
                        class="bar-column-group"
                        onmouseenter={() => hoveredIndex = i}
                        onmouseleave={() => hoveredIndex = null}
                        role="presentation"
                    >
                        <div class="bar-track">
                            <div
                                class="bar-fill {item.value >= 0 ? 'positive' : 'negative'}"
                                style="height: {(Math.abs(item.value) / maxBarValue) * 100}%;"
                            ></div>
                        </div>
                        <span class="bar-label">{item.label}</span>
                    </div>
                {/each}
            </div>
        {/if}
    </div>
</div>

<style>
    .chart-card {
        background-color: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        padding: 1.25rem;
        box-shadow: var(--shadow-sm);
        display: flex;
        flex-direction: column;
    }

    .chart-header {
        display: flex;
        align-items: center;
        justify-content: space-between;
        margin-bottom: 1rem;
    }

    .chart-title {
        font-size: 1rem;
        font-weight: 600;
        color: var(--text-main);
    }

    .chart-subtitle {
        font-size: 0.75rem;
        color: var(--text-muted);
    }

    .chart-legend {
        display: flex;
        align-items: center;
        gap: 1rem;
        font-size: 0.75rem;
        color: var(--text-sub);
    }

    .legend-item {
        display: flex;
        align-items: center;
        gap: 0.375rem;
    }

    .legend-dot {
        width: 8px;
        height: 8px;
        border-radius: 50%;
    }

    .legend-dot.revenue { background-color: var(--chart-revenue); }
    .legend-dot.expense { background-color: var(--chart-expense); }

    .chart-body {
        position: relative;
        width: 100%;
        display: flex;
        flex-direction: column;
        justify-content: flex-end;
    }

    .svg-canvas {
        width: 100%;
        height: calc(100% - 24px);
        overflow: visible;
    }

    .chart-node {
        cursor: pointer;
        transition: r 150ms ease;
    }

    .x-axis {
        display: flex;
        justify-content: space-between;
        padding-top: 0.5rem;
        border-top: 1px solid var(--border-color);
        font-size: 0.6875rem;
        color: var(--text-muted);
    }

    /* Donut Styles */
    .donut-wrapper {
        display: flex;
        align-items: center;
        justify-content: space-around;
        height: 100%;
        gap: 1.5rem;
    }

    .donut-svg {
        flex-shrink: 0;
    }

    .donut-segment {
        transition: stroke-width 150ms ease, opacity 150ms ease;
        cursor: pointer;
    }

    .donut-segment.hovered {
        stroke-width: 22;
    }

    .donut-legend {
        display: flex;
        flex-direction: column;
        gap: 0.5rem;
        flex: 1;
    }

    .donut-legend-row {
        display: flex;
        align-items: center;
        gap: 0.5rem;
        font-size: 0.75rem;
        padding: 0.25rem 0.5rem;
        border-radius: var(--radius-sm);
        transition: background-color 100ms;
    }

    .donut-legend-row.active {
        background-color: var(--bg-surface-hover);
    }

    .color-swatch {
        width: 10px;
        height: 10px;
        border-radius: 2px;
        flex-shrink: 0;
    }

    .slice-label {
        color: var(--text-main);
        font-weight: 500;
        flex: 1;
    }

    .slice-val {
        color: var(--text-muted);
        font-size: 0.75rem;
    }

    /* Bar Styles */
    .bar-chart-wrapper {
        display: flex;
        align-items: flex-end;
        justify-content: space-around;
        height: 100%;
        padding-top: 1rem;
    }

    .bar-column-group {
        display: flex;
        flex-direction: column;
        align-items: center;
        height: 100%;
        width: 40px;
        cursor: pointer;
    }

    .bar-track {
        flex: 1;
        width: 16px;
        background-color: var(--bg-surface-hover);
        border-radius: var(--radius-sm);
        display: flex;
        align-items: flex-end;
        overflow: hidden;
    }

    .bar-fill {
        width: 100%;
        border-radius: var(--radius-sm);
        transition: height 300ms cubic-bezier(0.4, 0, 0.2, 1), opacity 150ms;
    }

    .bar-fill.positive { background-color: var(--chart-revenue); }
    .bar-fill.negative { background-color: var(--chart-expense); }

    .bar-column-group:hover .bar-fill {
        opacity: 0.85;
    }

    .bar-label {
        font-size: 0.6875rem;
        color: var(--text-muted);
        margin-top: 0.5rem;
    }
</style>
