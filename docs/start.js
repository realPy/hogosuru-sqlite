import { start } from "./hogosuru.js";
start("app.wasm").catch((e) => {
  console.error(e);
  document.getElementById("message").textContent = "The page could not start. Reload it, or try another browser.";
});
