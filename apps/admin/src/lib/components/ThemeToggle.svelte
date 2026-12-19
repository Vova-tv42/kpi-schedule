<script lang="ts">
	import { toggleMode } from 'mode-watcher';
	import { Sun, Moon } from 'lucide-svelte';

	interface Props {
		class?: string;
	}

	let { class: className = '' }: Props = $props();
</script>

<button
	type="button"
	onclick={toggleMode}
	class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)] transition-colors duration-150 cursor-pointer shrink-0 {className}"
	title="Toggle color theme"
	aria-label="Toggle color theme"
>
	<span class="theme-dark-icon">
		<Sun size={16} strokeWidth={1.5} />
	</span>
	<span class="theme-light-icon">
		<Moon size={16} strokeWidth={1.5} />
	</span>
</button>

<style>
	.theme-dark-icon {
		display: none;
	}
	.theme-light-icon {
		display: inline-flex;
	}

	:global(.dark) .theme-dark-icon {
		display: inline-flex;
	}
	:global(.dark) .theme-light-icon {
		display: none;
	}
</style>
