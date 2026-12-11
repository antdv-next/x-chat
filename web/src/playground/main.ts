import { addCollection } from "@iconify/vue";
import { createApp } from "vue";
import rawLucide from "virtual:iconify-lucide";
import "../styles/tokens.css";
import "../styles/overrides.css";
import "virtual:uno.css";
import "./playground.css";
import Playground from "./Playground.vue";

addCollection(rawLucide);
createApp(Playground).mount("#playground");
