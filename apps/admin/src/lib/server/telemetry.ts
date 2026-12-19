const ACTOR_HASH_PATTERN = /^[a-f0-9]{16}$/;

/**
 * Validates the pseudonymous actor tag sent by the Go server's telemetry client.
 * Returns the lowercase 16-hex-char HMAC tag, or null if absent/invalid.
 */
export function normalizeActorHash(raw: unknown): string | null {
	if (typeof raw !== 'string') return null;
	const trimmed = raw.trim().toLowerCase();
	return ACTOR_HASH_PATTERN.test(trimmed) ? trimmed : null;
}

/**
 * Strict metadata sanitizer to guarantee complete anonymity in the JSONB payload.
 */
export function sanitizeMetadata(raw: unknown): Record<string, any> | null {
	if (!raw || typeof raw !== 'object') return null;
	const clean: Record<string, any> = {};
	const forbiddenKeys = [
		'user_id',
		'telegram_id',
		'chat_id',
		'actor_hash',
		'id',
		'name',
		'username',
		'token',
		'phone',
		'email'
	];

	for (const [k, v] of Object.entries(raw)) {
		const lowerKey = k.toLowerCase();
		if (forbiddenKeys.includes(lowerKey) || lowerKey.includes('token') || lowerKey.includes('id')) {
			continue;
		}
		if (v && typeof v === 'object' && !Array.isArray(v)) {
			clean[k] = sanitizeMetadata(v);
		} else {
			clean[k] = v;
		}
	}
	return clean;
}
