export type Theme = 'light' | 'sepia' | 'dark';
export interface ReaderSettings {
	theme: Theme;
	fontSize: number; // percent
	lineHeight: number;
	font: 'book' | 'serif' | 'sans';
	flow: 'paginated' | 'scrolled';
	width: 'narrow' | 'normal' | 'wide';
	spread: boolean; // two columns on wide screens
	justify: boolean;
}

export const defaults: ReaderSettings = {
	theme: 'light',
	fontSize: 100,
	lineHeight: 1.5,
	font: 'book',
	flow: 'paginated',
	width: 'normal',
	spread: true,
	justify: true
};

const KEY = 'weread.reader';

export function loadSettings(): ReaderSettings {
	let s: Partial<ReaderSettings> = {};
	try {
		s = JSON.parse(localStorage.getItem(KEY) ?? '{}');
	} catch {
		/* storage unavailable */
	}
	if (!s.theme && matchMedia('(prefers-color-scheme: dark)').matches) s.theme = 'dark';
	return { ...defaults, ...s };
}

export function saveSettings(s: ReaderSettings) {
	try {
		localStorage.setItem(KEY, JSON.stringify(s));
	} catch {
		/* storage unavailable */
	}
}

export const themes: Record<Theme, { bg: string; fg: string; link: string; label: string }> = {
	light: { bg: '#fbf9f5', fg: '#1f1b17', link: '#9a4b2f', label: 'Light' },
	sepia: { bg: '#f3e9d4', fg: '#4a3a2a', link: '#8a4a22', label: 'Sepia' },
	dark: { bg: '#141210', fg: '#d9d2c7', link: '#e3a07e', label: 'Dark' }
};

export const widths = { narrow: '560px', normal: '720px', wide: '960px' };

const fonts = {
	serif: "'Iowan Old Style', 'Palatino Linotype', Palatino, Georgia, serif",
	sans: "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
};

/** CSS injected into every book section. */
export function bookCSS(s: ReaderSettings): string {
	const t = themes[s.theme];
	const font =
		s.font === 'book'
			? ''
			: `body, p, li, blockquote, dd, dt, div, span, a, h1, h2, h3, h4, h5, h6 { font-family: ${fonts[s.font]} !important; }`;
	return `
	@namespace epub "http://www.idpf.org/2007/ops";
	html {
		color-scheme: ${s.theme === 'dark' ? 'dark' : 'light'};
		color: ${t.fg} !important;
		background: ${t.bg} !important;
		font-size: ${s.fontSize}% !important;
	}
	body { color: inherit !important; background: transparent !important; }
	a:link, a:visited { color: ${t.link} !important; }
	p, li, blockquote, dd {
		line-height: ${s.lineHeight} !important;
		text-align: ${s.justify ? 'justify' : 'start'};
		hyphens: auto;
		-webkit-hyphens: auto;
		widows: 2;
		orphans: 2;
	}
	[align="left"] { text-align: left; }
	[align="right"] { text-align: right; }
	[align="center"] { text-align: center; }
	pre { white-space: pre-wrap !important; }
	${s.theme === 'dark' ? 'img { filter: brightness(0.9); }' : ''}
	${font}
	aside[epub|type~="endnote"], aside[epub|type~="footnote"],
	aside[epub|type~="note"], aside[epub|type~="rearnote"] { display: none; }
	`;
}
