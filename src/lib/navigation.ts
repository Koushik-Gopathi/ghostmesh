import { router } from "expo-router";

type Route = Parameters<typeof router.replace>[0];

// Going "back" crashes with GO_BACK when there is nothing behind the screen
// (opened straight from the dev menu, or reached with router.replace).
// This goes back when it can, and otherwise lands on a sensible screen.
export function goBack(fallback: Route = "/") {
  if (router.canGoBack()) {
    router.back();
    return;
  }
  router.replace(fallback);
}
