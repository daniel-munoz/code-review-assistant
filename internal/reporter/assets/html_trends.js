// Data for the trend charts in the HTML report. Nothing here touches the page,
// so that TestTrendLogic can run this file in Node.

const HOUR_MS = 60 * 60 * 1000;
const MAX_TICKS = 6;
const MAX_DOTS = 60;
const RUN_COLUMNS = ['timestamp', 'git_commit', 'git_branch', 'preset', 'coverage_incomplete'];

// trendPoints places the runs from position first on by date. A run that didn't
// measure the metric keeps its place without a value, which breaks the line.
function trendPoints(data, first, key) {
    return data.runs.slice(first).map(run => ({ x: Date.parse(run.timestamp), y: run.metrics[key] }));
}

// trendPointSizes returns the radius of each dot. With many runs the line is
// enough, except for a value between two gaps, which has no line.
function trendPointSizes(points) {
    if (points.length <= MAX_DOTS) return points.map(() => 3);
    const missing = point => !point || point.y === null;
    return points.map((_, i) => missing(points[i - 1]) && missing(points[i + 1]) ? 2 : 0);
}

// trendRange returns the limits of the value axis, with some room around the
// values and the threshold.
function trendRange(points, threshold) {
    const values = points.map(point => point.y).concat(threshold).filter(Number.isFinite);
    if (values.length === 0) return { min: 0, max: 1 };
    const low = Math.min(...values), high = Math.max(...values);
    const room = (high - low) / 10 || high / 10 || 1;
    return { min: Math.max(0, low - room), max: high + room };
}

// trendTicks returns the positions of the date labels: midnights, or evenly
// spread times when the runs are less than two days apart.
function trendTicks(from, to) {
    if (from === to) return [from];
    const ticks = [];
    if (to - from < 48 * HOUR_MS) {
        for (let i = 0; i < MAX_TICKS; i++) ticks.push(from + i * (to - from) / (MAX_TICKS - 1));
        return ticks;
    }
    const step = Math.ceil((to - from) / (24 * HOUR_MS) / MAX_TICKS);
    const day = new Date(from);
    day.setHours(24, 0, 0, 0);
    // Moving by date instead of by hours stays at midnight when the clocks change.
    for (; day.getTime() <= to; day.setDate(day.getDate() + step)) ticks.push(day.getTime());
    return ticks;
}

function formatTrendValue(metric, value) {
    const digits = { minimumFractionDigits: metric.decimals, maximumFractionDigits: metric.decimals };
    return value.toLocaleString('en-US', digits) + metric.suffix;
}

// csvField quotes a field where CSV needs it. A spreadsheet would run text that
// starts like a formula, so that gets an apostrophe in front.
function csvField(value) {
    if (value === null || value === undefined) return '';
    let text = String(value);
    if (typeof value === 'string' && /^[=+\-@\t\r]/.test(text)) text = "'" + text;
    return /[",\r\n]/.test(text) ? '"' + text.replace(/"/g, '""') + '"' : text;
}

// trendCSV returns the runs from position first on, with the given metrics.
function trendCSV(data, first, keys) {
    const rows = data.runs.slice(first).map(run =>
        RUN_COLUMNS.map(column => run[column]).concat(keys.map(key => run.metrics[key])));
    return [RUN_COLUMNS.concat(keys)].concat(rows).map(row => row.map(csvField).join(',') + '\r\n').join('');
}
