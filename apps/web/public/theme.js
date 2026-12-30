// Sets light or dark before the page is first painted, so it is a file of its
// own and not part of the app. src/lib/theme.ts changes the choice.
(() => {
  const system = matchMedia("(prefers-color-scheme: dark)");
  const apply = () => {
    let choice = null;
    try {
      choice = localStorage.getItem("ticketer:theme");
    } catch {
      // The browser keeps nothing for this page, so it follows the system.
    }
    const dark = choice === "dark" || (choice !== "light" && system.matches);
    document.documentElement.classList.toggle("dark", dark);
  };
  apply();
  system.addEventListener("change", apply);
  addEventListener("storage", apply); // another tab, or src/lib/theme.ts
})();
