import type { Server } from "@/api/gen/signalbox";

/** Props of every server detail tab. */
export type ServerTabProps = {
  /** Server that the page shows, with its status and capability counts. */
  server: Server;
};
