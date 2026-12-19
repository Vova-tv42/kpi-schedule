import { json } from '@sveltejs/kit';
import { ensureSchema, getSQL } from '$lib/server/db';
import type { RequestHandler } from './$types';

export const GET: RequestHandler = async ({ url, locals }) => {
	if (!locals.user) {
		return json({ error: 'Unauthorized' }, { status: 401 });
	}

	await ensureSchema();
	const sql = getSQL();

	const limit = Math.min(Math.max(parseInt(url.searchParams.get('limit') || '50', 10), 1), 200);
	const offset = Math.max(parseInt(url.searchParams.get('offset') || '0', 10), 0);
	const actionType = url.searchParams.get('action_type') || '';
	const rawStatus = url.searchParams.get('status');
	const parsedStatus = rawStatus ? parseInt(rawStatus, 10) : null;
	const status = parsedStatus !== null && Number.isInteger(parsedStatus) ? parsedStatus : null;
	const search = url.searchParams.get('search')?.trim() || '';

	let rows;
	let countResult;

	// Build query with conditional filters safely
	if (actionType && status !== null && search) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE action_type = ${actionType} AND status_code = ${status} AND action_name ILIKE ${'%' + search + '%'}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions
			WHERE action_type = ${actionType} AND status_code = ${status} AND action_name ILIKE ${'%' + search + '%'};
		`;
	} else if (actionType && status !== null) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE action_type = ${actionType} AND status_code = ${status}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions
			WHERE action_type = ${actionType} AND status_code = ${status};
		`;
	} else if (actionType && search) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE action_type = ${actionType} AND action_name ILIKE ${'%' + search + '%'}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions
			WHERE action_type = ${actionType} AND action_name ILIKE ${'%' + search + '%'};
		`;
	} else if (status !== null && search) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE status_code = ${status} AND action_name ILIKE ${'%' + search + '%'}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions
			WHERE status_code = ${status} AND action_name ILIKE ${'%' + search + '%'};
		`;
	} else if (actionType) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE action_type = ${actionType}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions WHERE action_type = ${actionType};
		`;
	} else if (status !== null) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE status_code = ${status}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions WHERE status_code = ${status};
		`;
	} else if (search) {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			WHERE action_name ILIKE ${'%' + search + '%'}
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`
			SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions WHERE action_name ILIKE ${'%' + search + '%'};
		`;
	} else {
		rows = await sql`
			SELECT id, action_type, action_name, status_code, duration_ms, metadata, created_at
			FROM recent_actions
			ORDER BY created_at DESC
			LIMIT ${limit} OFFSET ${offset};
		`;
		countResult = await sql`SELECT COUNT(*) as total, COUNT(DISTINCT actor_hash) as unique_users FROM recent_actions;`;
	}

	const [last24hResult, retentionResult] = await Promise.all([
		sql`
			SELECT COUNT(DISTINCT actor_hash) as unique_users_24h
			FROM recent_actions
			WHERE actor_hash IS NOT NULL AND created_at >= NOW() - INTERVAL '24 hours';
		`,
		sql`
			SELECT value FROM admin_settings WHERE key = 'retention_hours' LIMIT 1;
		`
	]);

	const total = parseInt(countResult[0]?.total || '0', 10);
	const uniqueUsers = parseInt(countResult[0]?.unique_users || '0', 10);
	const uniqueUsers24h = parseInt(last24hResult[0]?.unique_users_24h || '0', 10);
	const parsedRetention = parseInt(retentionResult[0]?.value || '72', 10);
	const retentionHours = isNaN(parsedRetention) || parsedRetention <= 0 ? 72 : parsedRetention;

	return json({
		actions: rows,
		total,
		unique_users: uniqueUsers,
		unique_users_24h: uniqueUsers24h,
		retention_hours: retentionHours,
		limit,
		offset
	});
};
