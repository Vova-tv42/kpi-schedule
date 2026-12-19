import { describe, it, expect } from 'vitest';
import { normalizeActorHash, sanitizeMetadata } from './telemetry';

describe('Telemetry Privacy Helpers', () => {
	it('accepts valid 16-char lowercase hex actor hash', () => {
		expect(normalizeActorHash('a1b2c3d4e5f60718')).toBe('a1b2c3d4e5f60718');
		expect(normalizeActorHash('  A1B2C3D4E5F60718  ')).toBe('a1b2c3d4e5f60718');
	});

	it('rejects missing or malformed actor hashes', () => {
		expect(normalizeActorHash(undefined)).toBeNull();
		expect(normalizeActorHash(null)).toBeNull();
		expect(normalizeActorHash(123456789)).toBeNull();
		expect(normalizeActorHash('123456789')).toBeNull();
		expect(normalizeActorHash('not-a-hex-digest')).toBeNull();
		expect(normalizeActorHash('a1b2c3d4e5f60718ff')).toBeNull();
	});

	it('strips identifiers and actor_hash from metadata payload', () => {
		const clean = sanitizeMetadata({
			telegram_id: 123,
			chat_id: -100,
			actor_hash: 'a1b2c3d4e5f60718',
			username: 'student',
			table: 'users',
			nested: {
				token: 'secret',
				rows: 42
			}
		});

		expect(clean).toEqual({
			table: 'users',
			nested: {
				rows: 42
			}
		});
	});
});
