// Runs before the page is drawn, so that it does not flash in the other colours.
const THEME = "fm-admin-theme";
const setTheme = (theme) => {
    document.documentElement.dataset.theme = theme;
};
setTheme(localStorage.getItem(THEME) ?? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light"));
