// The dependency graph of the HTML report. The first two functions don't touch
// the page, so that TestGraphLogic can run this file in Node.

function visibleGraph(graph, kinds) {
    const nodes = graph.nodes.filter(node => kinds.includes(node.group));
    const ids = new Set(nodes.map(node => node.id));
    return { nodes, edges: graph.edges.filter(edge => ids.has(edge.from) && ids.has(edge.to)) };
}

// connections returns a package with the ones it imports or is imported by.
function connections(edges, id) {
    const imports = edges.filter(edge => edge.from === id);
    const importedBy = edges.filter(edge => edge.to === id);
    return {
        near: new Set([id, ...imports.map(edge => edge.to), ...importedBy.map(edge => edge.from)]),
        imports: imports.length,
        importedBy: importedBy.length
    };
}

// drawDependencyGraph returns a function that shows another graph instead.
function drawDependencyGraph(graph) {
    const FADED = 0.12;
    const TEXT = '#111827';
    const FADED_TEXT = 'rgba(17, 24, 39, 0.2)';
    const EDGE = '#9ca3af';

    const container = document.getElementById('dependencyGraph');
    const controls = document.getElementById('graph-controls');
    const status = document.getElementById('graph-status');
    const boxes = Array.from(controls.querySelectorAll('input[name="graph-type"]'));
    let network;

    // The layout starts from a fixed seed and takes a fixed number of steps, so
    // the same choice of types always looks the same.
    const options = {
        nodes: { shape: 'dot', size: 15, borderWidth: 2, borderWidthSelected: 4, font: { size: 12, face: 'Arial', color: TEXT } },
        edges: {
            arrows: 'to',
            smooth: { type: 'cubicBezier', forceDirection: 'horizontal', roundness: 0.4 }
        },
        physics: {
            barnesHut: {
                gravitationalConstant: -3000,
                centralGravity: 0.3,
                springLength: 150,
                springConstant: 0.04,
                damping: 0.09,
                avoidOverlap: 0.5
            },
            stabilization: { iterations: 200, updateInterval: 25 }
        },
        interaction: { hover: true, tooltipDelay: 100 },
        layout: { randomSeed: 1 }
    };

    function draw() {
        const visible = visibleGraph(graph, boxes.filter(box => box.checked).map(box => box.value));
        const edgeColor = (edge, opacity) => {
            const color = edge.color || EDGE;
            return { color, highlight: edge.color || '#6b7280', hover: color, opacity };
        };
        const nodes = new vis.DataSet(visible.nodes.map(node => ({
            id: node.id, label: node.label, title: node.title, value: node.value, color: node.color
        })));
        const edges = new vis.DataSet(visible.edges.map((edge, id) => ({
            id, from: edge.from, to: edge.to, width: edge.width, color: edgeColor(edge, 1)
        })));

        const showTotals = () => {
            status.textContent = 'Showing ' + visible.nodes.length + ' of ' + graph.nodes.length +
                ' packages.' + (visible.nodes.length > 0 ? ' Click one to highlight its connections.' : '');
        };

        // highlight fades everything that isn't connected to a package. Without
        // an id it brings everything back.
        const highlight = id => {
            const { near, imports, importedBy } = connections(visible.edges, id);
            nodes.update(visible.nodes.map(node => {
                const lit = id === undefined || near.has(node.id);
                return { id: node.id, opacity: lit ? 1 : FADED, font: { color: lit ? TEXT : FADED_TEXT } };
            }));
            edges.update(visible.edges.map((edge, index) => {
                const lit = id === undefined || edge.from === id || edge.to === id;
                return { id: index, color: edgeColor(edge, lit ? 1 : FADED) };
            }));
            if (id === undefined) {
                showTotals();
                return;
            }
            const name = visible.nodes.find(node => node.id === id).name;
            status.textContent = name + ' imports ' + imports + ' and is imported by ' + importedBy +
                ' of the packages shown. Click the background to go back.';
        };

        if (network) network.destroy();
        network = new vis.Network(container, { nodes, edges }, options);
        // Freeze the layout: large graphs never settle on their own.
        network.once('stabilizationIterationsDone', () => {
            network.setOptions({ physics: false });
            network.fit();
        });
        network.on('click', event => highlight(event.nodes[0]));
        showTotals();
    }

    function showCounts() {
        boxes.forEach(box => {
            const count = graph.nodes.filter(node => node.group === box.value).length;
            const label = box.parentElement.lastChild;
            label.textContent = label.textContent.replace(/\(\d+\)$/, '(' + count + ')');
            box.disabled = count === 0;
        });
    }

    boxes.forEach(box => box.addEventListener('change', draw));
    draw();
    controls.hidden = false;
    return next => {
        graph = next;
        showCounts();
        draw();
    };
}
