// Keyboard shortcuts: components register what they offer while they're
// mounted, one dispatcher (in the root layout) runs them, and the "?"
// overlay lists whatever is registered right now, so the help always
// matches the page you're on.

import { onDestroy } from 'svelte';

export interface Shortcut {
	/** Keys as KeyboardEvent.key values; "g h" is a sequence (g, then h). */
	keys: string[];
	label: string;
	/** What the help shows instead of keys, e.g. ["1–9"]. */
	show?: string[];
	/** Runs on the key. Return false to let the key through (e.g. to scroll). */
	run: (e: KeyboardEvent) => void | boolean;
	/** Only active while this returns true (also hides it from the help). */
	when?: () => boolean;
}

interface Scope {
	id: number;
	group: string;
	items: Shortcut[];
}

let nextId = 1;
// Plain array: only read when a key is pressed or the help opens.
let scopes: Scope[] = [];

/** Register shortcuts for as long as the calling component is mounted. */
export function useShortcuts(group: string, items: Shortcut[]) {
	const id = nextId++;
	scopes = [...scopes, { id, group, items }];
	onDestroy(() => {
		scopes = scopes.filter((s) => s.id !== id);
	});
}

/** The registered shortcuts, by group, for the help overlay. */
export function shortcutGroups() {
	const out: { group: string; items: Shortcut[] }[] = [];
	for (const s of scopes) {
		const items = s.items.filter((it) => !it.when || it.when());
		if (!items.length) continue;
		const g = out.find((o) => o.group === s.group);
		if (g) g.items.push(...items);
		else out.push({ group: s.group, items: [...items] });
	}
	return out;
}

const names: Record<string, string> = {
	ArrowLeft: '←',
	ArrowRight: '→',
	ArrowUp: '↑',
	ArrowDown: '↓',
	' ': 'Space',
	Escape: 'Esc',
	Enter: 'Enter',
	PageUp: 'PgUp',
	PageDown: 'PgDn'
};
/** Key caps for one key spec: "g h" -> ["g", "h"]. */
export const keyCaps = (spec: string) => (spec === ' ' ? ['Space'] : spec.split(' ').map((k) => names[k] ?? k));

const TEXT = 'textarea, select, [contenteditable=""], [contenteditable="true"], input:not([type=range]):not([type=checkbox]):not([type=radio]):not([type=button]):not([type=submit])';
const CONTROL = 'input, select';

let pending = '';
let pendingTimer: ReturnType<typeof setTimeout> | undefined;

/**
 * Handle a keydown from the window, or from a reader's iframe (pass those
 * on so shortcuts keep working while the book has focus).
 */
export function handleKey(e: KeyboardEvent) {
	if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return;
	if (e.key === 'Shift' || e.key === 'Control' || e.key === 'Alt' || e.key === 'Meta') return;
	const t = e.target as Element | null;
	const el = t && 'closest' in t ? t : null;
	// Typing: Esc just leaves the field.
	if (el?.closest(TEXT)) {
		if (e.key === 'Escape') (el as HTMLElement).blur?.();
		return;
	}
	// A modal dialog handles its own keys.
	if (document.querySelector('dialog[open]')) return;
	// Sliders and checkboxes keep their arrow keys; Esc leaves them and goes on.
	if (el?.closest(CONTROL)) {
		if (e.key !== 'Escape') return;
		(el as HTMLElement).blur();
	}
	// Enter and Space belong to a focused button or link.
	if ((e.key === 'Enter' || e.key === ' ') && el?.closest('button, a[href], summary, [role=button]')) return;

	const key = pending ? `${pending} ${e.key}` : e.key;
	const wasPending = pending;
	pending = '';
	clearTimeout(pendingTimer);

	// Page scopes (registered later) win over the global ones.
	for (let i = scopes.length - 1; i >= 0; i--) {
		for (const s of scopes[i].items) {
			if (!s.keys.includes(key) || (s.when && !s.when())) continue;
			if (s.run(e) === false) continue;
			e.preventDefault();
			return;
		}
	}
	// Start of a sequence?
	if (!wasPending && scopes.some((s) => s.items.some((it) => it.keys.some((k) => k.startsWith(e.key + ' '))))) {
		pending = e.key;
		pendingTimer = setTimeout(() => (pending = ''), 1500);
		e.preventDefault();
	}
}

export function toggleFullscreen() {
	if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
	else document.documentElement.requestFullscreen?.().catch(() => {});
}
