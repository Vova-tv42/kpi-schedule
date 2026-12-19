<script lang="ts">
	import { page } from '$app/state';
	import BrandMark from '$lib/components/BrandMark.svelte';
	import ThemeToggle from '$lib/components/ThemeToggle.svelte';
	import { ArrowRight } from 'lucide-svelte';

	const errorParam = $derived(page.url.searchParams.get('error'));
	const attemptedEmail = $derived(page.url.searchParams.get('email'));

	function getErrorMessage(err: string | null): string {
		switch (err) {
			case 'forbidden':
			case 'access_denied':
				return 'This Google account is not authorized to access the admin console.';
			case 'invalid_state':
				return 'Session expired. Please sign in again.';
			case 'token_exchange_failed':
				return 'Google authentication failed. Please try again.';
			case 'userinfo_failed':
				return 'Could not load your Google profile.';
			case 'no_email':
			case 'unverified_email':
				return 'A verified Google email address is required.';
			default:
				return err ? `Sign-in failed (${err}).` : '';
		}
	}
</script>

<svelte:head>
	<title>Sign in · KPI Schedule Admin</title>
</svelte:head>

<div class="min-h-screen bg-[var(--color-canvas)] flex flex-col items-center justify-center p-6 relative">
	<div class="absolute top-4 right-4 sm:top-6 sm:right-6">
		<ThemeToggle />
	</div>

	<div class="w-full max-w-sm rounded-2xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-float)] p-8 space-y-6 page-enter">
		<div class="flex items-center gap-3">
			<BrandMark size={24} class="shrink-0 text-[var(--color-fg)]" />
			<div>
				<h1 class="text-lg font-medium text-[var(--color-fg)] leading-tight">KPI Schedule</h1>
				<p class="text-xs text-[var(--color-fg-muted)]">Admin console</p>
			</div>
		</div>

		{#if errorParam}
			<div class="px-3.5 py-3 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)] leading-relaxed">
				<p>{getErrorMessage(errorParam)}</p>
				{#if attemptedEmail}
					<p class="mt-1 font-mono text-[var(--color-fg)]">{attemptedEmail}</p>
				{/if}
			</div>
		{/if}

		<div class="space-y-3">
			<a
				href="/auth/google"
				class="w-full h-10 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-[var(--color-btn-primary-fg)] text-sm font-medium inline-flex items-center justify-center gap-2.5 transition-colors duration-150 active:scale-[0.98]"
			>
				<svg class="w-4 h-4 shrink-0" viewBox="0 0 24 24" aria-hidden="true">
					<path fill="currentColor" d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92c-.26 1.37-1.04 2.53-2.21 3.31v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.09z"/>
					<path fill="currentColor" d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z"/>
					<path fill="currentColor" d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.06H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.94l2.85-2.22.81-.63z"/>
					<path fill="currentColor" d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.06l3.66 2.84c.87-2.6 3.3-4.52 6.16-4.52z"/>
				</svg>
				<span>Continue with Google</span>
				<ArrowRight size={15} strokeWidth={1.5} />
			</a>

			<p class="text-xs text-center text-[var(--color-fg-muted)]">
				Restricted to authorized Google accounts
			</p>
		</div>
	</div>
</div>
