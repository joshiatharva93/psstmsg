// Plays the Slack demo video only while it is on screen, and never for people who
// prefer reduced motion: they see the poster frame instead. The video has no sound.
const reduce = matchMedia("(prefers-reduced-motion: reduce)");

for (const video of document.querySelectorAll(".demo-video video")) {
  const io = new IntersectionObserver(([entry]) => {
    if (entry.isIntersecting && !reduce.matches) video.play().catch(() => {});
    else video.pause();
  }, { threshold: 0.35 });
  io.observe(video);
}
