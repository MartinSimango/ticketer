// Apple-style spring presets (WWDC "Designing Fluid Interfaces").
// Motion's { bounce, duration } maps closely to Apple's { damping, response }.

// Snappier critically-damped spring for small, frequent interactions.
export const springSnappy = {
  type: "spring",
  bounce: 0,
  duration: 0.3,
} as const;

// Momentum interaction (flick / drag release): slight bounce, only because
// the gesture itself carried momentum.
export const springMomentum = {
  type: "spring",
  bounce: 0.2,
  duration: 0.4,
} as const;
