/*
 * n-body
 * Known from: The Computer Language Benchmarks Game (n-body).
 *
 * Symplectic integration of the Sun and the four Jovian planets.
 * Parameters: 5000 steps of dt = 0.01.
 * Expected result: initial energy -0.169075164 (published); the final energy
 * for 1000 steps is -0.169087605 and for 50,000,000 steps -0.169059907.
 * The final energy for 5000 steps is -0.169020000 (verified against Node.js).
 * __result holds the final energy as a string with 9 decimals.
 */
(function () {
  var PI = Math.PI;
  var SOLAR_MASS = 4 * PI * PI;
  var DAYS_PER_YEAR = 365.24;

  function Body(x, y, z, vx, vy, vz, mass) {
    this.x = x;
    this.y = y;
    this.z = z;
    this.vx = vx;
    this.vy = vy;
    this.vz = vz;
    this.mass = mass;
  }

  function Jupiter() {
    return new Body(
      4.8414314424647209,
      -1.16032004402742839,
      -0.103622044471123109,
      0.00166007664274403694 * DAYS_PER_YEAR,
      0.00769901118419740425 * DAYS_PER_YEAR,
      -0.0000690460016972063023 * DAYS_PER_YEAR,
      0.000954791938424326609 * SOLAR_MASS
    );
  }

  function Saturn() {
    return new Body(
      8.34336671824457987,
      4.12479856412430479,
      -0.403523417114321381,
      -0.00276742510726862411 * DAYS_PER_YEAR,
      0.00499852801234917238 * DAYS_PER_YEAR,
      0.0000230417297573763929 * DAYS_PER_YEAR,
      0.000285885980666130812 * SOLAR_MASS
    );
  }

  function Uranus() {
    return new Body(
      12.894369562139131,
      -15.1111514016986312,
      -0.223307578892655734,
      0.00296460137564761618 * DAYS_PER_YEAR,
      0.0023784717395948095 * DAYS_PER_YEAR,
      -0.0000296589568540237556 * DAYS_PER_YEAR,
      0.0000436624404335156298 * SOLAR_MASS
    );
  }

  function Neptune() {
    return new Body(
      15.3796971148509165,
      -25.9193146099879641,
      0.179258772950371181,
      0.00268067772490389322 * DAYS_PER_YEAR,
      0.00162824170038242295 * DAYS_PER_YEAR,
      -0.000095159225451971587 * DAYS_PER_YEAR,
      0.0000515138902046611451 * SOLAR_MASS
    );
  }

  function Sun() {
    return new Body(0, 0, 0, 0, 0, 0, SOLAR_MASS);
  }

  function offsetMomentum(bodies) {
    var px = 0;
    var py = 0;
    var pz = 0;
    for (var i = 0; i < bodies.length; i++) {
      var b = bodies[i];
      px += b.vx * b.mass;
      py += b.vy * b.mass;
      pz += b.vz * b.mass;
    }
    bodies[0].vx = -px / SOLAR_MASS;
    bodies[0].vy = -py / SOLAR_MASS;
    bodies[0].vz = -pz / SOLAR_MASS;
  }

  function advance(bodies, dt) {
    var n = bodies.length;
    for (var i = 0; i < n; i++) {
      var bi = bodies[i];
      for (var j = i + 1; j < n; j++) {
        var bj = bodies[j];
        var dx = bi.x - bj.x;
        var dy = bi.y - bj.y;
        var dz = bi.z - bj.z;
        var dist2 = dx * dx + dy * dy + dz * dz;
        var mag = dt / (dist2 * Math.sqrt(dist2));

        bi.vx -= dx * bj.mass * mag;
        bi.vy -= dy * bj.mass * mag;
        bi.vz -= dz * bj.mass * mag;
        bj.vx += dx * bi.mass * mag;
        bj.vy += dy * bi.mass * mag;
        bj.vz += dz * bi.mass * mag;
      }
    }
    for (var k = 0; k < n; k++) {
      var b = bodies[k];
      b.x += dt * b.vx;
      b.y += dt * b.vy;
      b.z += dt * b.vz;
    }
  }

  function energy(bodies) {
    var e = 0;
    var n = bodies.length;
    for (var i = 0; i < n; i++) {
      var bi = bodies[i];
      e += 0.5 * bi.mass * (bi.vx * bi.vx + bi.vy * bi.vy + bi.vz * bi.vz);
      for (var j = i + 1; j < n; j++) {
        var bj = bodies[j];
        var dx = bi.x - bj.x;
        var dy = bi.y - bj.y;
        var dz = bi.z - bj.z;
        e -= (bi.mass * bj.mass) / Math.sqrt(dx * dx + dy * dy + dz * dz);
      }
    }
    return e;
  }

  var bodies = [Sun(), Jupiter(), Saturn(), Uranus(), Neptune()];
  var steps = 5000;

  offsetMomentum(bodies);
  var before = energy(bodies).toFixed(9);
  for (var s = 0; s < steps; s++) {
    advance(bodies, 0.01);
  }
  var after = energy(bodies).toFixed(9);

  globalThis.__result = after;
  if (typeof console !== "undefined") {
    console.log(before);
    console.log(after);
  }
})();
