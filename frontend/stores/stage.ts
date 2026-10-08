import { defineStore } from "pinia"
import type { MascotMood } from "~/lib/mascot"

// The robot on centre stage: big, over the page, for moments worth seeing — signing in and out, saved, failed.
// `blocking` scenes (work in progress) cover the page; others let clicks through and can be clicked away.
// `bare` scenes (loading) float over the page with no dimming behind the robot.
export type Scene = { mood: MascotMood; title: string; text?: string; blocking?: boolean; bare?: boolean }

let timer: ReturnType<typeof setTimeout> | undefined

// No robot over the page any more (owner, 2026-10-03 and 2026-10-08: "dẹp luôn hiệu ứng loading" — saving,
// signing in and out still showed it). show() and flash() keep their signatures for the callers but put nothing on
// screen; flash() resolves at once so nobody waits on a scene.
export const useStageStore = defineStore("stage", {
  state: () => ({ scene: null as Scene | null, seq: 0 }),
  actions: {
    show(_scene: Scene) {
      clearTimeout(timer)
      this.scene = null
      this.seq++
      return this.seq
    },
    hide(seq?: number) {
      if (seq !== undefined && seq !== this.seq) return
      clearTimeout(timer)
      this.scene = null
    },
    // Shows a scene for `ms`, then clears it; resolves when it is gone.
    flash(scene: Scene, _ms: number) {
      this.show(scene)
      return Promise.resolve()
    },
  },
})

export const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))
