/**
 * For every KeyboardAwareScrollView. When the keyboard hides, the library scrolls back to where it
 * thinks the screen was. On a screen that was never scrolled it thinks that is 0, but under a
 * header the top is above 0, so the first field ended up hidden behind the bar. Leaving the
 * position to UIKit ("layout" mode, no scrolling on hide) keeps it where it is.
 */
export const keyboardScroll = { mode: "layout", disableScrollOnKeyboardHide: true } as const;
