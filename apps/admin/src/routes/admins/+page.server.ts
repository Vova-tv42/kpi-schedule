import { redirect } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	if (!locals.user?.isSuperadmin) {
		throw redirect(303, '/');
	}
	throw redirect(303, '/settings#access');
};
