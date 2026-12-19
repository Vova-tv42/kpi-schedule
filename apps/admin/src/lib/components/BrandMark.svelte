<script lang="ts">
	interface Props {
		size?: number;
		class?: string;
	}

	let { size = 20, class: className = '' }: Props = $props();
</script>

<svg
	width={size}
	height={size}
	viewBox="0 0 20 20"
	fill="none"
	xmlns="http://www.w3.org/2000/svg"
	aria-hidden="true"
	class={className}
>
	<rect x="2" y="2" width="7" height="7" rx="1.75" fill="var(--color-accent)" />
	<rect x="11" y="2" width="7" height="7" rx="1.75" fill="currentColor" fill-opacity="0.22" />
	<rect x="2" y="11" width="7" height="7" rx="1.75" fill="currentColor" fill-opacity="0.22" />
	<rect x="11" y="11" width="7" height="7" rx="1.75" fill="currentColor" fill-opacity="0.45" />
</svg>
