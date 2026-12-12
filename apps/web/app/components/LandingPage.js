import { useEffect, useRef } from "react";
import { PublicFooter, PublicNav } from "./PublicShell";
import LandingDemo, { LandingTour } from "./LandingDemo.js";
import LandingBook from "./LandingBook.js";
import { usePrefersReducedMotion } from "../lib/useMotion.js";

export default function LandingPage() {
  const sceneRef = useRef(null);
  const reduced = usePrefersReducedMotion();

  useEffect(() => {
    if (reduced) return undefined;
    const root = sceneRef.current;
    if (!root) return undefined;
    const targets = root.querySelectorAll(".landing-beat h2, .landing-beat p, .landing-sample, .landing-light, .landing-skip, .landing-tour h2, .landing-tour > p, .landing-tour-copy, .landing-modes, .landing-demo-frame");
    const reveal = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        entry.target.classList.add("unfold");
        reveal.unobserve(entry.target);
      }
    }, { threshold: .12 });
    targets.forEach(target => reveal.observe(target));
    return () => reveal.disconnect();
  }, [reduced]);

  return <main className="public-shell landing-shell">
    <PublicNav />
    <div className="public-content landing-content" ref={sceneRef}>
      <div className="landing-scene" data-scene="ledger">
        <LandingBook sceneRef={sceneRef} />
        <LandingDemo sceneRef={sceneRef} />
      </div>

      <LandingTour />

      <PublicFooter />
    </div>
  </main>;
}
