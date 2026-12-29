// The directory treemap of the HTML report, as data and SVG text. Nothing here
// touches the page, so that TestTreemapLogic can run this file in Node.

const LABEL_CHAR = 7; // Width to allow for a character of a label
const LABEL_MIN_CHARS = 4;
const TITLE_HEIGHT = 28;
const LEGEND_GAP = 8;
const LEGEND_HEIGHT = 92; // With the gap above it
const INK = '#111827';
const NO_FUNCTIONS = '#d1d5db';

// directoriesTo returns the directories from the root to a path, both included.
function directoriesTo(root, path) {
    const found = [root];
    for (const name of path.split('/').filter(Boolean)) {
        found.push(found[found.length - 1].dirs.find(dir => dir.name === name));
    }
    return found;
}

// treemapEntry returns what to lay out for a directory: a tile for the files
// directly in it, or for each file if it is the open directory, and an entry
// for each subdirectory. An empty file still gets the area of one line.
function treemapEntry(dir, view) {
    const prefix = view.path ? view.path + '/' : '';
    let entries = [];
    if (dir === view) {
        entries = dir.files.map(file => ({
            weight: Math.max(file.loc, 1),
            tile: { label: file.name, path: prefix + file.name, stats: file, dir: null }
        }));
    } else if (dir.own.files > 0) {
        entries.push({
            weight: Math.max(dir.own.loc, 1),
            tile: { label: dir.path.slice(prefix.length), path: dir.path, stats: dir.own, dir }
        });
    }
    entries = entries.concat(dir.dirs.map(child => treemapEntry(child, view)));
    entries.sort((p, q) => q.weight - p.weight);
    return { weight: entries.reduce((sum, entry) => sum + entry.weight, 0), entries };
}

// squarify divides a box among entries by weight, largest first. It fills the
// box row by row along its shorter side, and closes a row when one more entry
// would make its tiles less square.
function squarify(entries, box) {
    const boxes = [];
    let rest = Object.assign({}, box);
    let restWeight = entries.reduce((sum, entry) => sum + entry.weight, 0);
    const worst = (row, weight) => {
        const side = Math.min(rest.w, rest.h);
        const depth = weight / restWeight * Math.max(rest.w, rest.h);
        return Math.max(...[row[0], row[row.length - 1]].map(entry => {
            const length = entry.weight / weight * side;
            return Math.max(length / depth, depth / length);
        }));
    };
    for (let i = 0; i < entries.length;) {
        const row = [entries[i]];
        let weight = entries[i].weight;
        for (let next = i + 1; next < entries.length; next++) {
            const wider = row.concat(entries[next]);
            if (worst(wider, weight + entries[next].weight) > worst(row, weight)) break;
            row.push(entries[next]);
            weight += entries[next].weight;
        }
        const across = rest.w >= rest.h; // The row is a column at the left
        const depth = weight / restWeight * (across ? rest.w : rest.h);
        let offset = 0;
        for (const entry of row) {
            const length = entry.weight / weight * (across ? rest.h : rest.w);
            boxes.push(across
                ? { x: rest.x, y: rest.y + offset, w: depth, h: length }
                : { x: rest.x + offset, y: rest.y, w: length, h: depth });
            offset += length;
        }
        rest = across
            ? { x: rest.x + depth, y: rest.y, w: rest.w - depth, h: rest.h }
            : { x: rest.x, y: rest.y + depth, w: rest.w, h: rest.h - depth };
        restWeight -= weight;
        i += row.length;
    }
    return boxes;
}

// layoutTreemap places everything below a directory. Its groups are the boxes
// of the subdirectories that hold more than one tile.
function layoutTreemap(view, box) {
    const tiles = [], groups = [];
    const place = (entry, area, depth) => {
        if (entry.tile) {
            tiles.push(Object.assign({}, entry.tile, area));
            return;
        }
        if (depth === 1 && entry.entries.length > 1) groups.push(area);
        const boxes = squarify(entry.entries, area);
        entry.entries.forEach((child, i) => place(child, boxes[i], depth + 1));
    };
    place(treemapEntry(view, view), box, 0);
    return { tiles, groups };
}

function treemapTiles(view, box) {
    return layoutTreemap(view, box).tiles;
}

function formatAverage(stats) {
    return stats.complexity === null ? 'none' : stats.complexity.toFixed(1);
}

// tileDetails returns the lines of a tooltip, starting with the path.
function tileDetails(tile) {
    const { stats, dir } = tile;
    const number = value => value.toLocaleString('en-US');
    const lines = [
        tile.path,
        'Lines of code: ' + number(stats.loc),
        'Average complexity: ' + formatAverage(stats) + (stats.complexity === null ? ' (no functions)' : ''),
        dir ? 'Files: ' + number(stats.files) : 'Functions: ' + number(stats.functions)
    ];
    if (dir && dir.dirs.length > 0) {
        lines.push('With subdirectories: ' + number(dir.total.loc) + ' lines, ' + formatAverage(dir.total) +
            ' average, ' + number(dir.total.files) + ' files');
    }
    return lines;
}

// fitLabel shortens a path to a width: to its last name, then to its start.
function fitLabel(text, width) {
    const chars = Math.floor(width / LABEL_CHAR);
    if (text.length <= chars) return text;
    const name = text.slice(text.lastIndexOf('/') + 1);
    if (name.length <= chars) return name;
    return chars < LABEL_MIN_CHARS ? '' : name.slice(0, chars - 1) + '…';
}

// escapeXML also drops the control characters that XML doesn't allow at all.
function escapeXML(text) {
    const entities = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
    return text.replace(/[\u0000-\u001f\ufffe\uffff]/g, ' ').replace(/[&<>"']/g, c => entities[c]);
}

function svgText(x, y, text, attributes) {
    return '<text x="' + x + '" y="' + y + '" fill="' + INK + '"' + (attributes || '') + '>' + escapeXML(text) + '</text>';
}

function tileSVG(tile, index) {
    const label = tile.h >= 20 ? fitLabel(tile.label, tile.w - 10) : '';
    const average = label && tile.h >= 38 && tile.stats.complexity !== null ? formatAverage(tile.stats) : '';
    // An inner svg element clips the label to the tile.
    return '<svg class="treemap-tile' + (tile.dir ? ' treemap-dir' : '') + '" data-tile="' + index + '" tabindex="-1" role="' +
        (tile.dir ? 'button' : 'img') + '" aria-label="' + escapeXML(tileDetails(tile).join('. ')) +
        '" x="' + tile.x + '" y="' + tile.y + '" width="' + tile.w + '" height="' + tile.h + '">' +
        '<rect width="100%" height="100%" fill="' + tile.stats.color + '" stroke="#ffffff" stroke-width="2"/>' +
        (label ? svgText(6, 16, label, ' font-weight="600"') : '') +
        (average ? svgText(6, 32, average) : '') + '</svg>';
}

// legendSVG draws the color scale, with a line at each threshold.
function legendSVG(scale, y, width) {
    const barWidth = Math.min(240, width - 120), end = scale.limit * 1.5;
    const at = value => value / end * barWidth;
    const stops = scale.stops.map(stop => '<stop offset="' + stop.value / end + '" stop-color="' + stop.color + '"/>');
    const lines = scale.stops.slice(1).map(stop =>
        '<line x1="' + at(stop.value) + '" x2="' + at(stop.value) + '" y1="' + (y + 20) + '" y2="' + (y + 42) + '" stroke="' + INK + '" stroke-width="2"/>');
    const values = scale.stops.map((stop, i) =>
        svgText(at(stop.value), y + 56, String(stop.value), i === 0 ? '' : ' text-anchor="middle"'));
    return '<defs><linearGradient id="treemap-scale">' + stops.join('') + '</linearGradient></defs>' +
        svgText(0, y + 14, 'Average complexity per function', ' font-weight="600"') +
        '<rect y="' + (y + 24) + '" width="' + barWidth + '" height="14" fill="url(#treemap-scale)"/>' + lines.join('') + values.join('') +
        svgText(0, y + 76, 'Limit for one function: ' + scale.limit) +
        '<rect x="' + (barWidth + 16) + '" y="' + (y + 24) + '" width="14" height="14" fill="' + NO_FUNCTIONS + '"/>' +
        svgText(barWidth + 36, y + 36, 'No functions');
}

// treemapSVG draws a directory with its legend. The height is that of the map
// alone. A title makes room for itself, for a picture outside the report.
function treemapSVG(view, scale, { width, height, title }) {
    const top = title ? TITLE_HEIGHT : 0;
    const full = top + height + LEGEND_HEIGHT;
    const { tiles, groups } = layoutTreemap(view, { x: 0, y: top, w: width, h: height });
    const outlines = groups.map(box => '<rect x="' + box.x + '" y="' + box.y + '" width="' + box.w + '" height="' + box.h +
        '" fill="none" stroke="' + INK + '" stroke-width="2" pointer-events="none"/>');
    return '<svg xmlns="http://www.w3.org/2000/svg" width="' + width + '" height="' + full + '" viewBox="0 0 ' + width + ' ' + full +
        '" font-family="Arial, sans-serif" font-size="12">' +
        (title ? '<rect width="100%" height="100%" fill="#ffffff"/>' + svgText(0, 18, title, ' font-size="16" font-weight="600"') : '') +
        tiles.map(tileSVG).join('') + outlines.join('') + legendSVG(scale, top + height + LEGEND_GAP, width) + '</svg>';
}

function exportName(path, extension) {
    const name = path.replace(/[^\p{L}\p{N}._]+/gu, '-');
    return 'heatmap' + (name ? '-' + name : '') + '.' + extension;
}
