// Scenes of the 3RDVN robot, each built from the poses of one GIF in the brand kit.
export type MascotMood =
  | "loading" // mascot-loading-loop: hourglass, then typing
  | "busy" // mascot-busy-loop: laptop, then typing
  | "success" // mascot-success-celebration: arms up, then the tick
  | "error" // mascot-error-concern: "!" sign, then the cross
  | "status" // mascot-status-loop: hourglass → laptop → typing → tick (a whole sign-in)
  | "hello" // favicon: wink, then wave
  | "bye" // favicon: wave, then wink
  | "idle" // laptop, standing still

export const mascotPoses: Record<MascotMood, string[]> = {
  loading: ["wait", "typing"],
  busy: ["laptop", "typing"],
  success: ["cheer", "check"],
  error: ["alert", "cross"],
  status: ["wait", "laptop", "typing", "check"],
  hello: ["wink", "wave"],
  bye: ["wave", "wink"],
  idle: ["laptop"],
}
