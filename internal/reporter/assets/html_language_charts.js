// Switches the Chart.js charts to the open language tab.

function showLanguageCharts() {
    const view = chartView();
    const update = (chart, container, data, apply) => {
        if (!chart) return;
        if (container) container.hidden = !data;
        if (!data) return;
        apply(chart.data, data);
        chart.update();
    };

    update(charts.complexity, null, view.complexityDist, (chart, data) => {
        chart.datasets[0].data = data.counts;
    });
    update(charts.coverage, document.getElementById('coverage-by-package'), view.coverageBreakdown, (chart, data) => {
        chart.labels = data.packages;
        Object.assign(chart.datasets[0], { data: data.coverages, backgroundColor: data.colors, borderColor: data.colors });
    });
    update(charts.issues, document.getElementById('issues-by-type'), view.issueCounts, (chart, data) => {
        chart.labels = data.types;
        [data.errorCount, data.warnCount, data.infoCount].forEach((counts, i) => { chart.datasets[i].data = counts; });
    });
}
document.addEventListener('languagechange:report', showLanguageCharts);
showLanguageCharts();
