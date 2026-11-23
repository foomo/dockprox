import "../bindings/events/index.js";
import { createApp } from "vue";
import App from "./App.vue";
import "./style.css";

// The window shows only its own assets: links and dropped files would
// navigate the webview away.
document.addEventListener(
  "click",
  (e) => {
    if ((e.target as Element | null)?.closest("a")) e.preventDefault();
  },
  true,
);
for (const ev of ["dragover", "drop"]) {
  document.addEventListener(ev, (e) => e.preventDefault());
}

createApp(App).mount("#app");
