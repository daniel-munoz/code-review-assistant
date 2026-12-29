package reporter

// htmlTemplateScripts contains the JavaScript code. The filters come first, so
// that they work even when the chart libraries can't be loaded.
const htmlTemplateScripts = `
    <script>
{{dashboardScript}}    </script>
    {{if .ChartData}}
    <script src="https://cdn.jsdelivr.net/npm/chart.js@4.4.0/dist/chart.umd.min.js"></script>
    {{if .ChartData.DependencyGraph}}
    <script src="https://unpkg.com/vis-network@9.1.9/dist/vis-network.min.js"></script>
    {{end}}
    <script>
        // Chart.js initialization
        const chartData = {{.ChartDataJSON}};

        // chartView returns the charts of the open language tab
        function chartView() {
            return (chartData.languages || {})[document.body.dataset.language] || chartData;
        }
        const charts = {};

        // Complexity Distribution Chart
        {{if .ChartData.ComplexityDist}}
        const complexityCtx = document.getElementById('complexityChart');
        if (complexityCtx && chartData.complexityDist) {
            charts.complexity = new Chart(complexityCtx, {
                type: 'bar',
                data: {
                    labels: chartData.complexityDist.ranges,
                    datasets: [{
                        label: 'Number of Functions',
                        data: chartData.complexityDist.counts,
                        backgroundColor: [
                            '#10b981',  // Green for 1-5
                            '#84cc16',  // Light green for 6-10
                            '#f59e0b',  // Yellow for 11-15
                            '#fb923c',  // Orange for 16-20
                            '#ef4444'   // Red for 20+
                        ],
                        borderColor: [
                            '#059669',
                            '#65a30d',
                            '#d97706',
                            '#ea580c',
                            '#dc2626'
                        ],
                        borderWidth: 1
                    }]
                },
                options: {
                    responsive: true,
                    maintainAspectRatio: true,
                    plugins: {
                        legend: {
                            display: false
                        },
                        tooltip: {
                            callbacks: {
                                label: function(context) {
                                    return context.parsed.y + ' functions with complexity ' + context.label;
                                }
                            }
                        }
                    },
                    scales: {
                        y: {
                            beginAtZero: true,
                            ticks: {
                                stepSize: 1
                            }
                        }
                    }
                }
            });
        }
        {{end}}

        // Coverage Breakdown Chart
        {{if .ChartData.CoverageBreakdown}}
        const coverageCtx = document.getElementById('coverageChart');
        if (coverageCtx && chartData.coverageBreakdown) {
            charts.coverage = new Chart(coverageCtx, {
                type: 'bar',
                data: {
                    labels: chartData.coverageBreakdown.packages,
                    datasets: [{
                        label: 'Coverage %',
                        data: chartData.coverageBreakdown.coverages,
                        backgroundColor: chartData.coverageBreakdown.colors,
                        borderColor: chartData.coverageBreakdown.colors,
                        borderWidth: 1
                    }]
                },
                options: {
                    indexAxis: 'y',
                    responsive: true,
                    maintainAspectRatio: true,
                    plugins: {
                        legend: {
                            display: false
                        },
                        tooltip: {
                            callbacks: {
                                label: function(context) {
                                    return context.parsed.x.toFixed(1) + '% coverage';
                                }
                            }
                        }
                    },
                    scales: {
                        x: {
                            beginAtZero: true,
                            max: 100,
                            ticks: {
                                callback: function(value) {
                                    return value + '%';
                                }
                            }
                        }
                    }
                }
            });
        }
        {{end}}

        // Issues by Type Chart
        {{if .ChartData.IssueCounts}}
        const issuesCtx = document.getElementById('issuesChart');
        if (issuesCtx && chartData.issueCounts) {
            charts.issues = new Chart(issuesCtx, {
                type: 'bar',
                data: {
                    labels: chartData.issueCounts.types,
                    datasets: [
                        {
                            label: 'Errors',
                            data: chartData.issueCounts.errorCount,
                            backgroundColor: '#ef4444',
                            borderColor: '#dc2626',
                            borderWidth: 1
                        },
                        {
                            label: 'Warnings',
                            data: chartData.issueCounts.warnCount,
                            backgroundColor: '#f59e0b',
                            borderColor: '#d97706',
                            borderWidth: 1
                        },
                        {
                            label: 'Info',
                            data: chartData.issueCounts.infoCount,
                            backgroundColor: '#3b82f6',
                            borderColor: '#2563eb',
                            borderWidth: 1
                        }
                    ]
                },
                options: {
                    responsive: true,
                    maintainAspectRatio: true,
                    plugins: {
                        legend: {
                            display: true,
                            position: 'top'
                        },
                        tooltip: {
                            mode: 'index',
                            intersect: false
                        }
                    },
                    scales: {
                        x: {
                            stacked: true
                        },
                        y: {
                            stacked: true,
                            beginAtZero: true,
                            ticks: {
                                stepSize: 1
                            }
                        }
                    }
                }
            });
        }
        {{end}}

        {{if .ChartData.Languages}}
{{languageChartsScript}}
        {{end}}

        // Dependency Graph Visualization
        {{if .ChartData.DependencyGraph}}
{{graphScript}}
        const showGraph = drawDependencyGraph(chartView().dependencyGraph || chartData.dependencyGraph);
        {{if .ChartData.Languages}}
        const showLanguageGraph = () => {
            const graph = chartView().dependencyGraph;
            document.getElementById('dependency-graph').hidden = !graph;
            if (graph) showGraph(graph);
        };
        document.addEventListener('languagechange:report', showLanguageGraph);
        showLanguageGraph();
        {{end}}
        {{end}}
    </script>
    {{if .ChartData.Treemap}}
    <script>
{{treemapScript}}    </script>
    {{end}}
    {{with .ChartData.Trends}}{{if .Runs}}
    <script>
{{trendsScript}}    </script>
    {{end}}{{end}}
    {{end}}
</body>
</html>
`
