<script lang="ts">
	import './layout.css';
	import { ModeWatcher } from 'mode-watcher';
	import { page } from '$app/state';
	import Navbar from '$lib/components/Navbar.svelte';
	import TelemetryHeader from '$lib/components/TelemetryHeader.svelte';

	let { data, children } = $props();
	const user = $derived(data.user);
	const pathname = $derived(page.url.pathname);

	let isPublicRoute = $derived(pathname === '/login' || pathname.startsWith('/auth/'));
	let mobileMenuOpen = $state(false);

	function toggleMobileMenu() {
		mobileMenuOpen = !mobileMenuOpen;
	}

	function closeMobileMenu() {
		mobileMenuOpen = false;
	}
</script>

<ModeWatcher defaultMode="dark" track={true} />

{#if isPublicRoute || !user}
	<main class="min-h-screen bg-[var(--color-canvas)] text-[var(--color-fg)]">
		{@render children()}
	</main>
{:else}
	<div class="flex h-screen overflow-hidden bg-[var(--color-canvas)] text-[var(--color-fg)]">
		<Navbar {user} mobileOpen={mobileMenuOpen} onCloseMobile={closeMobileMenu} />

		<div class="flex-1 flex flex-col min-w-0 overflow-hidden">
			<TelemetryHeader {user} onToggleMobile={toggleMobileMenu} />
			<main class="flex-1 overflow-y-auto bg-[var(--color-canvas)]">
				<div class="max-w-[1440px] mx-auto px-4 py-6 sm:px-8 sm:py-8">
					{@render children()}
				</div>
			</main>
		</div>
	</div>
{/if}
