import "./tooltips.mjs";
import { mountSpacePicker } from "./space-context.mjs";
import { mountSpaceReset } from "./space-reset.mjs";
import {selectedResetPreservationDetail} from "./platform-contributions.mjs";
import { createApp } from "./application.mjs";

await mountSpacePicker();
mountSpaceReset({preservationDetail:selectedResetPreservationDetail});
await createApp();
