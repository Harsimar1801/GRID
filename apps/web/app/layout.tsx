import "@fontsource-variable/geist/index.css";
import "./style.css";
import "./views.css";
export const metadata = {
  title: "GRID · Computing console",
  description:
    "Manage dataset workloads, workers and scheduling on a private GRID cluster.",
};
export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
