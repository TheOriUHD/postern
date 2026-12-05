/**
 * Runs before the page is laid out (a blocking script in <head>): tells the
 * stylesheet which platform this is, so nothing jumps after the first paint
 * (the title-bar strip exists on a Mac only).
 */
document.documentElement.dataset.platform = (window as { mcLocal?: { platform?: string } }).mcLocal?.platform ?? "";
