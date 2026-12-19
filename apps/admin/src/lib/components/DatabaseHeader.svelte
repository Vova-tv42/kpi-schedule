<script lang="ts">
	import type { Snippet } from 'svelte';
	import { Lock } from 'lucide-svelte';

	interface Props {
		activeTab: 'tables' | 'query';
		user?: { role: string } | null;
		actions?: Snippet;
	}

	let { activeTab, user = null, actions }: Props = $props();
	const isReadOnly = $derived(user?.role === 'read-only');
</script>

<div class="space-y-4">
	<div class="flex flex-wrap items-center justify-between gap-4">
		<h1 class="text-2xl font-medium text-[var(--color-fg)] tracking-[-0.015em]">Database</h1>
		{#if actions}
			<div class="flex items-center gap-2">
				{@render actions()}
			</div>
		{/if}
	</div>

	<nav
		aria-label="Database sections"
		class="flex items-center gap-6 border-b border-[var(--color-border)]"
	>
		<a
			href="/database"
			aria-current={activeTab === 'tables' ? 'page' : undefined}
			class="relative pb-3 text-sm font-medium transition-colors duration-150 {activeTab === 'tables'
				? 'text-[var(--color-fg)]'
				: 'text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)]'}"
		>
			Tables
			{#if activeTab === 'tables'}
				<span class="absolute inset-x-0 bottom-[-1px] h-[2px] bg-[var(--color-accent)]"></span>
			{/if}
		</a>

		{#if isReadOnly}
			<span
				class="pb-3 text-sm font-medium text-[var(--color-fg-muted)] inline-flex items-center gap-1.5 cursor-not-allowed opacity-70"
				title="Requires read-write access"
			>
				<span>SQL console</span>
				<Lock size={14} strokeWidth={1.5} />
			</span>
		{:else}
			<a
				href="/database/query"
				aria-current={activeTab === 'query' ? 'page' : undefined}
				class="relative pb-3 text-sm font-medium transition-colors duration-150 {activeTab === 'query'
					? 'text-[var(--color-fg)]'
					: 'text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)]'}"
			>
				SQL console
				{#if activeTab === 'query'}
					<span class="absolute inset-x-0 bottom-[-1px] h-[2px] bg-[var(--color-accent)]"></span>
				{/if}
			</a>
		{/if}
	</nav>
</div>
