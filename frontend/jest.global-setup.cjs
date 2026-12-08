// The tests run in a time zone other than UTC, so a time shown in UTC rather than in the
// viewer's own zone reads differently from what they expect.
module.exports = () => {
  process.env.TZ = "Asia/Kolkata";
};
