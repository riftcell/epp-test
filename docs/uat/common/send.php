<?php
// Usage: php docs/uat/common/send.php [-a host:port] [--no-login] [--sleep N] frame.xml ...
// Logs in (common/login.xml) unless --no-login, then sends each XML file as an EPP frame (RFC 5734) over TLS and prints result code + msg. RAW=1 also prints the full response.
$addr = '127.0.0.1:7700'; $login = true; $files = [];
for ($i = 1; $i < $argc; $i++) {
  if ($argv[$i] === '-a') $addr = $argv[++$i];
  elseif ($argv[$i] === '--no-login') $login = false;
  elseif ($argv[$i] === '--sleep') $files[] = ['sleep', (int)$argv[++$i]];
  else $files[] = ['file', $argv[$i]];
}
$ctx = stream_context_create(['ssl' => ['verify_peer' => false, 'verify_peer_name' => false]]);
$t0 = microtime(true);
$c = @stream_socket_client("tls://$addr", $en, $es, 10, STREAM_CLIENT_CONNECT, $ctx);
if (!$c) { echo "connect failed: $es\n"; exit(1); }
function rd($c) {
  $h = fread($c, 4);
  if ($h === false || strlen($h) < 4) return null;
  $n = unpack('N', $h)[1] - 4; $b = '';
  while (strlen($b) < $n) { $x = fread($c, $n - strlen($b)); if ($x === false || $x === '') return null; $b .= $x; }
  return $b;
}
function wr($c, $x) { fwrite($c, pack('N', strlen($x) + 4) . $x); }
function show($label, $r, $t0) {
  $t = sprintf('%5.1fs', microtime(true) - $t0);
  if ($r === null) { echo "$t $label: CONNECTION CLOSED\n"; exit(0); }
  if (preg_match('/<(?:\w+:)?greeting/', $r)) { echo "$t $label: greeting\n"; return; }
  preg_match('/result code="(\d+)"/', $r, $m); preg_match('/<(?:\w+:)?msg[^>]*>([^<]*)/', $r, $g);
  $extra = preg_match('/<(?:\w+:)?creData.*?<(?:\w+:)?name>([^<]*)/s', $r, $n) ? "  [created name: {$n[1]}]" : '';
  echo "$t $label: " . ($m[1] ?? '?') . ' ' . ($g[1] ?? '') . "$extra\n";
  if (getenv('RAW')) echo $r, "\n";
}
show('greeting', rd($c), $t0);
if ($login) { wr($c, file_get_contents(__DIR__ . '/login.xml')); show('login', rd($c), $t0); }
foreach ($files as [$k, $v]) {
  if ($k === 'sleep') { echo "      sleeping {$v}s\n"; sleep($v); continue; }
  wr($c, file_get_contents($v)); show(basename($v), rd($c), $t0);
}
