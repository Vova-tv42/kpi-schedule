<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		variant?: 'lime' | 'amber' | 'emerald' | 'crimson' | 'slate' | 'cyan' | 'violet';
		size?: 'sm' | 'md';
		dot?: boolean;
		class?: string;
		children?: Snippet;
	}

	let { variant = 'slate', size = 'sm', dot = false, class: className = '', children }: Props = $props();

	const variantStyles = {
		lime: 'bg-[var(--color-accent-soft)] text-[var(--color-accent)] border-[color-mix(in_srgb,var(--color-accent)_22%,transparent)]',
		amber:
			'bg-[var(--color-warning-soft)] text-[var(--color-warning)] border-[color-mix(in_srgb,var(--color-warning)_22%,transparent)]',
		emerald:
			'bg-[var(--color-positive-soft)] text-[var(--color-positive)] border-[color-mix(in_srgb,var(--color-positive)_22%,transparent)]',
		crimson:
			'bg-[var(--color-negative-soft)] text-[var(--color-negative)] border-[color-mix(in_srgb,var(--color-negative)_22%,transparent)]',
		slate: 'bg-[var(--color-raised)] text-[var(--color-fg-secondary)] border-[var(--color-border)]',
		cyan: 'bg-[var(--color-info-soft)] text-[var(--color-info)] border-[color-mix(in_srgb,var(--color-info)_22%,transparent)]',
		violet:
			'bg-[var(--color-duplicate-soft)] text-[var(--color-duplicate)] border-[color-mix(in_srgb,var(--color-duplicate)_22%,transparent)]'
	};

	const dotColors = {
		lime: 'bg-[var(--color-accent)]',
		amber: 'bg-[var(--color-warning)]',
		emerald: 'bg-[var(--color-positive)]',
		crimson: 'bg-[var(--color-negative)]',
		slate: 'bg-[var(--color-fg-muted)]',
		cyan: 'bg-[var(--color-info)]',
		violet: 'bg-[var(--color-duplicate)]'
	};

	const sizeStyles = {
		sm: 'px-2 py-0.5 text-xs font-medium',
		md: 'px-2.5 py-1 text-xs font-medium'
	};
</script>

<span
	class="inline-flex items-center gap-1.5 rounded-md border font-sans leading-4 whitespace-nowrap {variantStyles[
		variant
	]} {sizeStyles[size]} {className}"
>
	{#if dot}
		<span class="w-1.5 h-1.5 rounded-full shrink-0 {dotColors[variant]}"></span>
	{/if}
	{@render children?.()}
</span>
