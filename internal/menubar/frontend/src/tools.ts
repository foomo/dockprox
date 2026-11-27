// The "Connect your tools" snippets, built from the running listen
// address. They are shown to copy, never written anywhere (Decision Q1).

export type ToolTab = { id: string; label: string; why: string; snippet: string; note?: string };

// proxyURLs returns the proxy URL for the Mac itself and for containers,
// which reach the host's loopback through host.docker.internal.
export function proxyURLs(listen: string): { local: string; container: string } | null {
  const m = listen.match(/^(?:\[(.+)\]|([^:]*)):(\d+)$/);
  if (!m) return null;

  const port = m[3];
  let host = m[1] ?? m[2] ?? "";
  if (host === "" || host === "0.0.0.0" || host === "::") host = "127.0.0.1";
  if (host.includes(":")) host = `[${host}]`;

  return { local: `http://${host}:${port}`, container: `http://host.docker.internal:${port}` };
}

export function toolTabs(listen: string): ToolTab[] {
  const urls = proxyURLs(listen);
  if (!urls) return [];

  const { local, container } = urls;

  return [
    {
      id: "terminal",
      label: "Terminal",
      why: "Most command line tools read these variables. Add them to ~/.zshrc so every new shell uses dockprox.",
      snippet: `export HTTP_PROXY=${local}\nexport HTTPS_PROXY=${local}`,
    },
    {
      id: "docker-desktop",
      label: "Docker Desktop",
      why: "Settings → Resources → Proxies → Manual proxy configuration. Use this address for both the HTTP and the HTTPS proxy.",
      snippet: local,
      note: "This covers image pulls only, not containers or builds.",
    },
    {
      id: "docker-cli",
      label: "Docker CLI config",
      why: "In ~/.docker/config.json, Docker passes these to build RUN steps and new containers. Inside a container, 127.0.0.1 is the container itself.",
      snippet: JSON.stringify({ proxies: { default: { httpProxy: container, httpsProxy: container } } }, null, 2),
      note: `For a single container: docker run -e HTTPS_PROXY=${container} …`,
    },
    {
      id: "other",
      label: "Other tools",
      why: "Tools with their own proxy setting take an HTTP proxy at this address. dockprox sends only the hosts of your routes through a connection; everything else goes direct.",
      snippet: local,
    },
  ];
}
