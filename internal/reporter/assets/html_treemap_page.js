// Connects html_treemap.js to the page: drilling down, details and export.

const HEIGHT = 480;
const PNG_SCALE = 2;
const { scale } = chartData.treemap;
let { root } = chartView().treemap;
const byId = id => document.getElementById(id);
const canvas = byId('treemap-canvas');
const crumbs = byId('treemap-path');
const tooltip = byId('treemap-tooltip');
let view = root, width = 0, tiles = [];

const elements = () => Array.from(canvas.querySelectorAll('.treemap-tile'));

function draw() {
    hideDetails();
    canvas.innerHTML = treemapSVG(view, scale, { width, height: HEIGHT });
    tiles = treemapTiles(view, { x: 0, y: 0, w: width, h: HEIGHT });
    // Only one tile is a tab stop. The arrow keys move between them.
    elements()[0].setAttribute('tabindex', '0');
}

function open(dir) {
    view = dir;
    draw();
    crumbs.replaceChildren(...directoriesTo(root, view.path).map(step => {
        const item = document.createElement('li');
        const label = document.createElement(step === view ? 'span' : 'button');
        label.textContent = step.name;
        if (step === view) {
            label.setAttribute('aria-current', 'location');
        } else {
            label.type = 'button';
            label.className = 'treemap-crumb';
            label.addEventListener('click', () => { open(step); focusTile(0); });
        }
        item.append(label);
        return item;
    }));
    const total = view.total;
    byId('treemap-status').textContent = total.loc.toLocaleString('en-US') + ' lines of code in ' +
        total.files.toLocaleString('en-US') + (total.files === 1 ? ' file' : ' files') + ', average complexity ' + formatAverage(total);
}

function focusTile(index) {
    const all = elements();
    all.forEach((element, i) => element.setAttribute('tabindex', i === index ? '0' : '-1'));
    all[index].focus({ preventScroll: true });
}

// Details

function showDetails(element, x, y) {
    tooltip.replaceChildren(...tileDetails(tiles[element.dataset.tile]).map(text => {
        const line = document.createElement('div');
        line.textContent = text;
        return line;
    }));
    tooltip.hidden = false;
    const { width: w, height: h } = tooltip.getBoundingClientRect();
    tooltip.style.left = Math.max(8, Math.min(x + 14, innerWidth - w - 8)) + 'px';
    tooltip.style.top = (y + 14 + h > innerHeight ? Math.max(8, y - h - 14) : y + 14) + 'px';
}

function hideDetails() {
    tooltip.hidden = true;
}

const tileOf = event => event.target.closest('.treemap-tile');

canvas.addEventListener('pointermove', event => {
    const element = tileOf(event);
    if (element) showDetails(element, event.clientX, event.clientY);
    else hideDetails();
});
canvas.addEventListener('pointerleave', hideDetails);
canvas.addEventListener('focusin', event => {
    const element = tileOf(event);
    if (!element || !element.matches(':focus-visible')) return;
    const box = element.getBoundingClientRect();
    showDetails(element, box.left, box.top + Math.min(box.height, 32));
});
canvas.addEventListener('focusout', hideDetails);
window.addEventListener('scroll', hideDetails, { passive: true });

// Drilling down

function activate(element) {
    const { dir } = tiles[element.dataset.tile];
    if (!dir) return;
    open(dir);
    focusTile(0);
}

canvas.addEventListener('click', event => {
    const element = tileOf(event);
    if (element) activate(element);
});
canvas.addEventListener('keydown', event => {
    const element = tileOf(event);
    if (!element) return;
    const index = Number(element.dataset.tile), last = tiles.length - 1;
    const moves = { ArrowRight: index + 1, ArrowDown: index + 1, ArrowLeft: index - 1, ArrowUp: index - 1, Home: 0, End: last };
    if (event.key in moves) {
        event.preventDefault();
        focusTile(Math.max(0, Math.min(last, moves[event.key])));
    } else if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault();
        activate(element);
    } else if (event.key === 'Escape') {
        hideDetails();
    }
});

// Export

function exportSVG() {
    const title = directoriesTo(root, view.path).map(dir => dir.name).join(' / ');
    return treemapSVG(view, scale, { width, height: HEIGHT, title });
}

function download(blob, extension) {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(blob);
    link.download = exportName(view.path, extension);
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

byId('treemap-svg').addEventListener('click', () => {
    download(new Blob([exportSVG()], { type: 'image/svg+xml' }), 'svg');
});
byId('treemap-png').addEventListener('click', () => {
    const image = new Image();
    image.onload = () => {
        const bitmap = document.createElement('canvas');
        bitmap.width = image.width * PNG_SCALE;
        bitmap.height = image.height * PNG_SCALE;
        bitmap.getContext('2d').drawImage(image, 0, 0, bitmap.width, bitmap.height);
        bitmap.toBlob(blob => download(blob, 'png'));
    };
    image.src = 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(exportSVG());
});

// The section has no width while it is folded, so wait until it has one.
byId('treemap').hidden = false;
new ResizeObserver(() => {
    const now = Math.floor(canvas.clientWidth);
    if (now === 0 || now === width) return;
    width = now;
    open(view);
}).observe(canvas);

document.addEventListener('languagechange:report', () => {
    root = view = chartView().treemap.root;
    if (width > 0) open(root);
});
