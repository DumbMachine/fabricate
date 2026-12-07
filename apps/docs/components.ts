import {defineComponents} from "blume";

import LinkBadge from "../../packages/docs-content/_components/LinkBadge.astro";
import SupportCopy from "../../packages/docs-content/_components/SupportCopy.astro";
import CommandOutput from "../../packages/docs-content/resources/_components/CommandOutput.astro";
import IncludedIntegrations from "../../packages/docs-content/resources/environments/_components/IncludedIntegrations.astro";
import IntegrationCompatibility from "../../packages/docs-content/resources/_components/IntegrationCompatibility.astro";
import IntegrationsCatalog from "../../packages/docs-content/resources/_components/IntegrationsCatalog.astro";
import ProductScreen from "../../packages/docs-content/resources/_components/ProductScreen.astro";
import ResourceCoverage from "../../packages/docs-content/resources/_components/ResourceCoverage.astro";
import ResourceScenarios from "../../packages/docs-content/resources/_components/ResourceScenarios.astro";
import SupportedOperations from "../../packages/docs-content/resources/_components/SupportedOperations.astro";

export default defineComponents({
  mdx: {
    CommandOutput,
    IncludedIntegrations,
    IntegrationCompatibility,
    IntegrationsCatalog,
    LinkBadge,
    ProductScreen,
    ResourceCoverage,
    ResourceScenarios,
    SupportCopy,
    SupportedOperations,
  },
});
