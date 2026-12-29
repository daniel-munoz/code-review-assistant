// Connects the logic in html_filters.js to the page. The report is complete
// without this script: it adds controls, and hides what doesn't match.

const APPLY_DELAY_MS = 150;
const COUNT_AT_END = / \([\d,]+\)$/;
const byId = id => document.getElementById(id);
const all = (selector, root) => Array.from((root || document).querySelectorAll(selector));

const searchBox = byId('search');
const fileBox = byId('filter-file');
// By the filter that each one sets. A report has no authors without --include-blame.
const selects = Object.entries({ detector: byId('filter-detector'), author: byId('filter-author') }).filter(([, select]) => select);
const severityBoxes = all('input[name="severity"]');
const chips = byId('active-filters');
const clearButton = byId('clear-filters');
const languageTabs = all('[data-language-tab]');
const projectMenu = byId('project-menu');
const views = all('[data-view]');

const issues = all('#issue-list [data-item]').map(element => ({
    element,
    severity: element.dataset.severity,
    detector: element.dataset.detector,
    file: element.dataset.file,
    author: element.dataset.author,
    language: element.dataset.language,
    projects: projectsOf(element),
    text: searchText(element)
}));

// Everything else that the search covers: table rows, files and packages.
const entries = all('[data-item]')
    .filter(element => !element.closest('#issue-list'))
    .map(element => {
        const view = element.closest('[data-view]');
        return {
            element, text: searchText(element), language: element.dataset.language, projects: projectsOf(element),
            view: view ? view.dataset.view : undefined
        };
    });

const groups = all('[data-group]').map(element => {
    const note = document.createElement('p');
    note.className = 'no-matches';
    note.hidden = true;
    element.after(note);
    const items = issues.concat(entries).filter(item => element.contains(item.element));
    return { element, note, items, saysEmpty: element.closest('[data-says-empty]') !== null };
});

let filters = emptyFilters();
let shownView = '';

function searchText(element) {
    return (element.textContent + ' ' + (element.dataset.text || '')).replace(/\s+/g, ' ').toLowerCase();
}

function projectsOf(element) {
    return element.dataset.projects && JSON.parse(element.dataset.projects);
}

// Filtering

function setFilters(next) {
    filters = next;
    showInControls();
    applyFilters();
    updateHash();
}

function applyFilters() {
    showView();
    const matches = issueMatcher(filters);
    const words = searchWords(filters.q);
    let shownIssues = 0, shownEntries = 0;
    issues.forEach(issue => {
        const show = matches(issue);
        issue.element.hidden = !show;
        if (show) shownIssues++;
    });
    entries.forEach(entry => {
        const show = inView(entry, filters) && matchesWords(entry.text, words);
        entry.element.hidden = !show;
        if (show) shownEntries++;
    });

    const active = isNarrowed(filters);
    groups.forEach(group => {
        const matched = group.items.some(item => !item.element.hidden);
        const available = group.items.some(item => inView(item, filters));
        group.element.hidden = !matched;
        // The section itself says so when a language or project has no results.
        group.note.hidden = matched || (!available && group.saysEmpty);
        group.note.textContent = available ? 'Nothing here matches the active filters.' : 'Nothing to list for this ' + (filters.project ? 'project.' : 'language.');
        // Open what the filters narrowed, or the result would stay out of sight.
        if (active && (group.element.id === 'issue-list' || (matched && words.length > 0))) {
            openAround(group.element);
        }
    });

    showStatus(shownIssues, shownEntries, words.length > 0);
    showChips(active);
}

function showStatus(shownIssues, shownEntries, searching) {
    const count = (shown, total, noun) => shown.toLocaleString('en-US') + ' of ' + total.toLocaleString('en-US') + ' ' + noun;
    const available = items => items.filter(item => inView(item, filters)).length;
    const parts = [];
    if (issues.length > 0) parts.push(count(shownIssues, available(issues), 'issues'));
    if (searching && entries.length > 0) parts.push(count(shownEntries, available(entries), 'table rows, files and packages'));
    byId('filter-status').textContent = parts.length > 0 ? 'Showing ' + parts.join(' and ') : '';
}

function showChips(active) {
    chips.replaceChildren();
    if (filters.q) addChip('Search', filters.q, { q: '' });
    filters.severity.forEach(severity =>
        addChip('Severity', severity, { severity: filters.severity.filter(other => other !== severity) }));
    if (filters.detector) addChip('Detector', detectorLabel(filters.detector), { detector: '' });
    if (filters.author) addChip('Introduced by', filters.author, { author: '' });
    if (filters.file) addChip('File', filters.file, { file: '' });
    clearButton.hidden = !active;
}

// showView switches everything outside the filtered lists to the chosen language
// or project. The scripts of the charts listen for the event, and read the view
// from the body when they start.
function showView() {
    const shown = viewOf(filters);
    if (shown === shownView) return;
    shownView = shown;
    document.body.dataset.shownView = shown;
    languageTabs.forEach(tab => tab.setAttribute('aria-pressed', String(tab.dataset.languageTab === shown)));
    if (projectMenu) projectMenu.value = filters.project;
    views.forEach(view => { view.hidden = view.dataset.view !== shown; });
    selects.forEach(([key, select]) => Array.from(select.options).filter(option => option.value).forEach(option => {
        const count = issues.filter(issue => issue[key] === option.value && inView(issue, filters)).length;
        option.textContent = option.textContent.replace(COUNT_AT_END, '') + ' (' + count + ')';
    }));
    document.dispatchEvent(new Event('viewchange:report'));
}

function addChip(name, value, change) {
    const chip = document.createElement('button');
    chip.type = 'button';
    chip.className = 'chip';
    chip.textContent = name + ': ' + value + ' ×';
    chip.setAttribute('aria-label', 'Remove filter ' + name + ': ' + value);
    chip.addEventListener('click', () => {
        setFilters(Object.assign({}, filters, change));
        // The chip is gone, so keep the keyboard focus nearby.
        (chips.querySelector('button') || searchBox).focus();
    });
    chips.append(chip);
}

function detectorLabel(detector) {
    const option = all('#filter-detector option').find(o => o.value === detector);
    return option ? option.textContent.replace(COUNT_AT_END, '') : detector;
}

// Controls. A report without issues has only the search box.

function showInControls() {
    searchBox.value = filters.q;
    severityBoxes.forEach(box => { box.checked = filters.severity.includes(box.value); });
    if (fileBox) fileBox.value = filters.file;
    selects.forEach(([key, select]) => {
        // A shared link can name a detector or author that has nothing in this report.
        if (!Array.from(select.options).some(o => o.value === filters[key])) {
            select.add(new Option(filters[key] + ' (0)', filters[key]));
        }
        select.value = filters[key];
    });
}

function readControls() {
    filters = Object.assign({}, filters, {
        q: searchBox.value.trim(),
        severity: severityBoxes.filter(box => box.checked).map(box => box.value),
        file: fileBox ? fileBox.value.trim() : filters.file
    });
    selects.forEach(([key, select]) => { filters[key] = select.value; });
    applyFilters();
    updateHash();
}

let applyTimer;
[searchBox, fileBox].filter(Boolean).forEach(box => box.addEventListener('input', () => {
    clearTimeout(applyTimer);
    applyTimer = setTimeout(readControls, APPLY_DELAY_MS);
}));
severityBoxes.concat(selects.map(([, select]) => select)).forEach(control => control.addEventListener('change', readControls));
clearButton.addEventListener('click', () => {
    setFilters(Object.assign(emptyFilters(), { language: filters.language, project: filters.project }));
    searchBox.focus();
});
languageTabs.forEach(tab => tab.addEventListener('click', () => {
    setFilters(Object.assign({}, filters, { language: tab.dataset.languageTab, project: '' }));
}));
if (projectMenu) {
    projectMenu.addEventListener('change', () => {
        setFilters(Object.assign({}, filters, { language: '', project: projectMenu.value }));
    });
}

// URL hash

function updateHash() {
    const hash = formatFilterHash(filters);
    if (!hash && !hasFilterParams(location.hash)) return;
    try {
        history.replaceState(null, '', location.href.split('#')[0] + (hash ? '#' + hash : ''));
    } catch (error) {
        // Some viewers refuse this, for example in a sandboxed frame. The
        // filters still work, only the link doesn't change.
    }
}

function followHash() {
    if (location.hash === '' || hasFilterParams(location.hash)) {
        filters = parseFilterHash(location.hash);
        // A shared link can name a language or project that this report doesn't have.
        if (!languageTabs.some(tab => tab.dataset.languageTab === filters.language)) filters.language = '';
        if (!projectMenu || !Array.from(projectMenu.options).some(o => o.value === filters.project)) filters.project = '';
        showInControls();
        applyFilters();
        if (filters.severity.length > 0 || filters.detector || filters.author || filters.file) reveal('issues');
    } else {
        reveal(location.hash.slice(1));
    }
}
window.addEventListener('hashchange', followHash);

// Navigation

function openAround(element) {
    for (let e = element; e; e = e.parentElement) {
        if (e.tagName === 'DETAILS') e.open = true;
    }
}

function reveal(id) {
    const target = byId(id);
    if (!target) return;
    openAround(target);
    target.scrollIntoView();
    target.tabIndex = -1;
    target.focus({ preventScroll: true });
}

all('a.stat-card').forEach(card => card.addEventListener('click', event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    const { severity, detector } = card.dataset;
    // Show exactly the issues that the card counts, so drop the other filters.
    if (severity || detector) {
        setFilters(Object.assign(emptyFilters(), {
            severity: severity ? [severity] : [], detector: detector || '', language: filters.language, project: filters.project
        }));
    }
    reveal(card.hash.slice(1));
}));

const sections = all('details.section');
byId('expand-all').addEventListener('click', () => sections.forEach(section => { section.open = true; }));
byId('collapse-all').addEventListener('click', () => sections.forEach(section => { section.open = false; }));

// Sorting

all('table[data-sortable]').forEach(table => {
    const headers = all('thead th', table);
    headers.forEach((header, column) => {
        const button = document.createElement('button');
        button.type = 'button';
        button.className = 'sort-button';
        button.append(...header.childNodes);
        header.append(button);
        button.addEventListener('click', () => {
            const direction = header.getAttribute('aria-sort') === 'ascending' ? -1 : 1;
            headers.forEach(other => other.removeAttribute('aria-sort'));
            header.setAttribute('aria-sort', direction === 1 ? 'ascending' : 'descending');
            sortRows(table.tBodies[0], column, direction);
        });
    });
});

function sortRows(body, column, direction) {
    const rows = Array.from(body.rows);
    const keys = rows.map(row => {
        const cell = row.cells[column];
        return 'sort' in cell.dataset ? cell.dataset.sort : cell.textContent.trim();
    });
    body.append(...sortedOrder(keys, direction).map(index => rows[index]));
}

all('[data-needs-js]').forEach(element => { element.hidden = false; });
followHash();
