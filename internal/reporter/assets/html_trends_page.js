// Connects html_trends.js to the page. The numbers and trends are in the page
// already: this draws the charts, and updates everything when a control changes.

const data = chartData.trends;
const controls = document.getElementById('trend-controls');
const periodSelect = document.getElementById('trend-period');
const thresholdBox = document.getElementById('trend-thresholds');
const csvButton = document.getElementById('trend-csv');
const metricBoxes = Array.from(controls.querySelectorAll('input[name="trend-metric"]'));
const cards = data.metrics.map(metric => {
    const element = document.querySelector('[data-trend="' + metric.key + '"]');
    return { metric, element, chart: null };
});
const theme = getComputedStyle(document.documentElement);
const color = name => theme.getPropertyValue(name).trim();

const currentPeriod = () => data.periods.find(period => String(period.days) === periodSelect.value);
const shownMetrics = () => metricBoxes.filter(box => box.checked).map(box => box.value);
const showThresholds = () => thresholdBox.checked;

const thresholdLine = {
    id: 'thresholdLine',
    afterDatasetsDraw(chart, _, options) {
        if (!Number.isFinite(options.value)) return;
        const { ctx, chartArea, scales } = chart;
        const y = scales.y.getPixelForValue(options.value);
        ctx.save();
        ctx.strokeStyle = color('--danger');
        ctx.setLineDash([6, 4]);
        ctx.beginPath();
        ctx.moveTo(chartArea.left, y);
        ctx.lineTo(chartArea.right, y);
        ctx.stroke();
        ctx.restore();
    }
};

function chartOptions(metric) {
    return {
        responsive: true,
        maintainAspectRatio: false,
        interaction: { mode: 'nearest', axis: 'x', intersect: false },
        plugins: {
            legend: { display: false },
            tooltip: { displayColors: false, callbacks: tooltipTexts(metric) }
        },
        scales: {
            x: {
                type: 'linear',
                grid: { display: false },
                afterBuildTicks(axis) {
                    axis.ticks = trendTicks(axis.min, axis.max).map(value => ({ value }));
                },
                ticks: {
                    maxRotation: 0,
                    autoSkipPadding: 12,
                    callback(value) {
                        const short = this.max - this.min < 48 * HOUR_MS;
                        return new Date(value).toLocaleString(undefined, short
                            ? { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }
                            : { month: 'short', day: 'numeric' });
                    }
                }
            },
            y: {
                ticks: {
                    maxTicksLimit: 5,
                    callback: value => value.toLocaleString('en-US') + metric.suffix
                }
            }
        }
    };
}

function tooltipTexts(metric) {
    const runOf = item => data.runs[currentPeriod().first + item.dataIndex];
    return {
        title: items => items.length > 0 ? new Date(items[0].parsed.x).toLocaleString() : '',
        label: item => metric.label + ': ' + formatTrendValue(metric, item.parsed.y),
        footer(items) {
            if (items.length === 0) return '';
            const run = runOf(items[0]);
            const lines = [[run.git_commit.slice(0, 7), run.git_branch].filter(Boolean).join(' · ')];
            if (run === data.runs[data.runs.length - 1]) lines.push('This report');
            if (metric.key === 'coverage' && run.coverage_incomplete) lines.push('Coverage is incomplete');
            return lines.filter(Boolean);
        }
    };
}

function drawChart(card, first) {
    const { metric } = card;
    const points = trendPoints(data, first, metric.key);
    const threshold = showThresholds() ? metric.threshold : null;
    if (!card.chart) {
        card.chart = new Chart(card.element.querySelector('canvas'), {
            type: 'line',
            data: { datasets: [{ borderColor: color('--primary'), backgroundColor: color('--primary'), borderWidth: 2, clip: 8 }] },
            options: chartOptions(metric),
            plugins: [thresholdLine]
        });
    }
    const { chart } = card;
    Object.assign(chart.data.datasets[0], { data: points, pointRadius: trendPointSizes(points) });
    chart.options.plugins.thresholdLine = { value: threshold };

    const range = trendRange(points, threshold);
    chart.options.scales.y.suggestedMin = range.min;
    chart.options.scales.y.suggestedMax = range.max;
    if (metric.suffix === '%') chart.options.scales.y.max = 100;

    // The same dates in every chart, also where a metric is missing.
    const from = points[0].x, to = points[points.length - 1].x;
    const room = from === to ? HOUR_MS : 0;
    chart.options.scales.x.min = from - room;
    chart.options.scales.x.max = to + room;
    chart.update('none');
}

function showSummary(card, summary) {
    const field = name => card.element.querySelector('[data-field="' + name + '"]');
    field('latest').textContent = summary.latest;
    field('direction').textContent = summary.direction;
    field('direction').className = 'trend-direction ' + summary.class;
    field('change').textContent = summary.change;
    card.element.querySelector('canvas').setAttribute('aria-label',
        [card.metric.label, summary.latest, summary.direction, summary.change].filter(Boolean).join('. '));
    const threshold = field('threshold');
    if (threshold) threshold.hidden = !showThresholds();
}

function update() {
    const period = currentPeriod();
    const shown = shownMetrics();
    cards.forEach(card => {
        card.element.hidden = !shown.includes(card.metric.key);
        showSummary(card, period.trends[card.metric.key]);
        if (window.Chart && !card.element.hidden) drawChart(card, period.first);
    });
    document.getElementById('trend-notes').replaceChildren(...period.notes.map(text => {
        const note = document.createElement('p');
        note.className = 'notice';
        note.textContent = 'Note: ' + text;
        return note;
    }));
    const count = data.runs.length - period.first;
    document.getElementById('trend-status').textContent = 'Showing ' + count + ' of ' + data.runs.length + ' runs';
    csvButton.disabled = shown.length === 0;
}

function downloadCSV() {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([trendCSV(data, currentPeriod().first, shownMetrics())], { type: 'text/csv' }));
    link.download = 'trends.csv';
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

[periodSelect, thresholdBox].concat(metricBoxes).forEach(control => control.addEventListener('change', update));
csvButton.addEventListener('click', downloadCSV);
document.getElementById('trend-offline').hidden = Boolean(window.Chart);
cards.forEach(card => { card.element.querySelector('.trend-canvas').hidden = !window.Chart; });
controls.hidden = false;
update();
