// Preloaded by bun test (bunfig.toml): a DOM and a loader for .vue files.
import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { compileScript, parse } from "@vue/compiler-sfc";
import { plugin } from "bun";

GlobalRegistrator.register();

plugin({
  name: "vue",
  setup(build) {
    build.onLoad({ filter: /\.vue$/ }, async (args) => {
      const source = await Bun.file(args.path).text();
      const { descriptor, errors } = parse(source, { filename: args.path });
      if (errors.length > 0) {
        throw errors[0];
      }

      const script = compileScript(descriptor, { id: args.path, inlineTemplate: true });

      return { contents: script.content, loader: "ts" };
    });
  },
});
