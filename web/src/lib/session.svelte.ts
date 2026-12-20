// Who is signed in. The root layout loads this before rendering any page,
// and pages read it to hide what only admins can do (the server enforces
// the same rules; hiding just keeps readers from hitting dead ends).

import { api, type Me } from './api.ts';

export const session = $state<{ user: Me | null; setup: boolean; loaded: boolean }>({
	user: null,
	setup: false,
	loaded: false
});

export async function loadSession() {
	const r = await api.auth();
	session.user = r.user;
	session.setup = r.setup;
	session.loaded = true;
	return r;
}

export const isAdmin = () => !!session.user?.admin;

/** Sign-in is off on this server: everyone is the admin, no accounts. */
export const signInOff = () => session.user?.via === 'off';
