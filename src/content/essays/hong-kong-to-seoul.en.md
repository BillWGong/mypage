---
id: "hong-kong-to-seoul-en"
slug: "hong-kong-to-seoul"
language: "en"
translationGroup: "hong-kong-to-seoul"
title: "Moving nine sites from Hong Kong to Seoul"
description: "I had to move nine sites while keeping the others online. Here’s how I decided which writes to stop and tested the update downloads before changing DNS."
author: "BillW Gong"
publishedAt: "2026-12-20"
updatedAt: "2026-12-20"
cover: "/essays/hong-kong-to-seoul/cover.jpg"
coverAlt: "A red network cable crosses the water between two stacks of servers, with Hong Kong and Seoul on opposite shores."
coverWidth: 1800
coverHeight: 720
shareImage: "/essays/hong-kong-to-seoul/share-en.jpg"
externalLinks: [{"label": "X Articles", "url": "https://x.com/yankaxh1207/status/2134652688201916437"}]
draft: false
---

# Moving nine sites from Hong Kong to Seoul

BillW Gong

The Alibaba Cloud server LCY and I share was coming up for renewal. After comparing a few rounds of offers, we decided to move the projects we use most from Hong Kong to Tencent Cloud in Seoul. We got a much better deal there. My initial plan was to install the BaoTa control panel on both machines and use its one-click migration tool.

One of the projects I’ve been working on lately is DSH Go Mac. Its analytics dashboard, DSH Insights, has a document root listed in BaoTa. If you packed up that entire directory, you’d get every page in the dashboard and precisely zero analytics records.

All the files in there are static. The browser fetches the data from an API. Nginx forwards those requests to a Node.js service managed by systemd, which reads from and writes to SQLite. The app uses the same hostname to check for updates and download installers. The update manifest and the DMGs live outside the document root, too. To move that one hostname, I needed to know where each request went after it reached Nginx.

That’s where I started putting together the inventory.

## Working backwards from a hostname

The old machine had 45 Nginx virtual host configs. Some domains had expired, some had long since pointed elsewhere, and a few older sites needed to stay up in Hong Kong. We settled on nine sites across ten hostnames. One site served both the apex domain and its `www` subdomain.

I used two AI agents for the move. Muse helped me check the hosting providers’ terms and set up a guard against traffic overages. TRAE connected to both servers, inventoried the old environment, ran the syncs and tested the results. I decided what to move, which services had to stay up and when to switch over. I also changed some of the DNS records by hand.

Here’s why I wanted TRAE for this job. Say I want to find out which database a site uses. I start with `server_name` in Nginx, find the matching `server` block and read through its `location` blocks. If I hit a `proxy_pass`, I need to find the process listening on the other end, then look at its systemd unit, startup arguments and environment files. A drop-in might override what I just read in the main unit. Now do that again for the next hostname.

I could have TRAE trace those paths in one pass and list the files and running processes it actually found under each hostname. That gave me something concrete to check for omissions. These three services, for instance, all sat behind Nginx but had quite different things to bring along.

| Project | What handles the requests | What else had to move |
| --- | --- | --- |
| DSH Go Mac / Insights | Static dashboard, Node.js | Analytics database, backup job, update manifest and installers |
| LMWiki CN | Static admin UI, Python / Uvicorn | Admin database, published APKs and the release signing key |
| LCY’s download link resolver (NFD) | PHP site, Java service | Application settings, bundled JRE and the H2 database |

LMWiki CN needed an extra check. A freshly deployed backend could start up and tell the client which version was current. If we’d generated a new signing key in the process, though, existing installations might reject future updates. I added the release public key returned by each server to the comparison.

At one point I even considered shipping new builds of the apps and requiring everyone to upgrade to the versions that talked to Seoul. Then I remembered I’d used hostnames throughout the clients. We checked the core code, built frontend assets and update manifests for the old IP and found no hardcoded references there. I could skip the releases.

## Zero and a missing reading

When the new server came online that afternoon, I had Muse tackle something only tangentially related to the move.

The new plan keeps billing for outbound traffic after the monthly allowance runs out. We serve installers from the machine, and neither of us wanted to find out about a spike in downloads from the bill. I asked Muse to deploy a cloud function outside the server to check the remaining allowance every five minutes and shut the machine down if it got too low. The function could keep running even if a service on the machine was in trouble.

The first test shut the server down. We hadn’t put a single site on it yet.

The function read the wrong field in the API response and ended up with a value of zero for the remaining allowance. The comparison and the shutdown that followed both worked as written.

There are two inputs worth testing separately here. In one, the request succeeds, we find the right instance and the right month’s traffic package, and the remaining allowance really is zero. In the other, we never get a valid reading. If the parser returns a number and defaults to zero, the code that decides whether to shut down the server has already lost the distinction.

I asked Muse to handle invalid readings separately, sending an alert on a failed check and escalating after repeated failures. For testing, I wanted the function to log the decision first and leave the actual shutdown for a separate, controlled test. There’s a tradeoff. Leaving the machine running when the API fails still leaves us open to overage charges. Five minutes is how often we poll. I couldn’t establish how frequently the provider updates the usage figures, so I can’t put a guaranteed upper bound on those charges.

## Rehearsing the move in Seoul

BaoTa’s full-server migration installs the panel on the destination, which could overwrite settings we’d already put in place in Seoul. The API migration tool could handle sites and databases, but we’d still have to move the standalone services in the table separately. Disk space was getting tight in Hong Kong, too. There wasn’t much room to make a local archive of all the sites.

We used rsync over SSH, with the new machine pulling directly from the old one. Nothing had to make a round trip through my Mac. As long as the old sites were taking requests, I treated that copy as a rehearsal. We could transfer the files and restore a first set of databases ahead of time. The copies taken after we stopped writes would be authoritative for the cutover.

Two details mattered just as much on the last sync as on the first.

The first was file ownership. The web account was called `www` on both servers, but the numeric user and group IDs differed. Some files on the old machine even showed up under the group `games`. We checked what those files were for and used rsync’s `--usermap` and `--groupmap` to assign the relevant files to the new web account, leaving root-owned files with root. Loading the homepage is a poor test for this. Reading a static file takes different permissions from creating a journal alongside a database.

The other was LMWiki’s Python virtual environment. We were moving from Alibaba Cloud Linux to Debian. Both had Python 3.11, but I opted to rebuild the venv in Seoul and reinstall the 40 packages listed by `pip freeze` on the old server. We excluded that directory from every subsequent rsync. Otherwise the final pass could have mixed files from the old environment back into the one we’d just built.

All 40 packages matched, yet `pip check` failed. The backend and Certbot shared a virtual environment on the old machine. Certbot’s dependencies required a newer version of `cryptography` than the one installed. The conflict was already there in Hong Kong. Running `certbot certificates` listed the existing certificates just fine, but that told us very little about the code paths involved in renewing them.

I kept the backend dependencies as they were and gave Certbot its own environment. We changed the scheduled job to use it, too. That last step is easy to miss. If you test the new Certbot by hand but leave an absolute path to the old one in cron, a different program will be doing the renewal a few months from now.

## Testing the new sites before changing DNS

I wanted to test Seoul with the URLs the clients already used, without sending anyone else there early. We used curl’s `--resolve` throughout the rehearsal. Here’s what that looked like with an example hostname and a documentation IP address.

```bash
curl --resolve updates.example.com:443:192.0.2.10 \
  https://updates.example.com/updates/latest.json
```

This connection goes to the specified IP while the hostname in the URL stays `updates.example.com`. That lets us exercise both the SNI sent during the TLS handshake and Nginx’s choice of virtual host. Requesting an IP address and setting the HTTP `Host` header manually can’t change the TLS handshake that’s already taken place.

Several sites normally sit behind Cloudflare. One origin had a self-signed certificate, and we could reproduce the direct connection’s certificate validation error on the old server. For that site, I kept the origin response comparison separate from the public HTTPS test. The former could tell us whether the move changed the origin’s behavior. For the latter we had to wait for the switch and request the public hostname with certificate verification enabled.

What to compare depended on the endpoint. LMWiki’s configuration, release public key and latest release metadata should match exactly, so we could hash the responses. The health check includes the current time. Hash the entire response and even the same machine might fail a second later. We also repeated the admin requests without credentials and checked that they still returned `401`.

Some results looked less reassuring. One NFD parsing endpoint returned `500` for the request in the rehearsal script. Replaying it on the old machine gave us the same status code and response size. That establishes that the old deployment behaved the same way for this request. Can the service resolve a valid share link? Two `500` responses can’t answer that. I’d keep those as separate checks in an acceptance test.

We split the installer checks up, too. For the DSH Go Mac DMG, we computed the SHA-256 of the entire file on each machine and compared it with the value in the update manifest. From the public internet we sent a `HEAD` request to check the length, then requested `Range: bytes=0-1023` and compared the response with the first 1 KiB on disk.

That let us verify the complete file transfer locally and do a cheap spot check on what the public URL served. It doesn’t replace downloading the whole file over the public route and hashing it again. We didn’t do that last test.

## Moving the databases at cutover

The first draft of the plan called for shutting down Nginx in Hong Kong. That would have taken the older sites and our WebDAV archive offline, too. Other sites still used MySQL, and we’d need to connect to it for the final logical dump.

We put just the sites we were moving into maintenance mode, with the old server returning `503` for those hostnames. We stopped the three standalone backends and paused the relevant scheduled jobs. Nginx and MySQL could keep serving everything else. To establish that writes had stopped, we still had to check the background processes and jobs. Seeing a maintenance page in a browser only tells you that one way in is closed.

We hit a snag pausing the jobs. The certificate renewal command ran through a wrapper script, so the first search for the command name missed it. An escaping error in the subsequent edit briefly wiped out root’s entire crontab. We had a backup, restored it, matched the right entry and commented out just that line. Next time I’ll write the proposed table to a temporary file, check that it isn’t empty and verify that the diff touches only the expected line before handing it to crontab.

Once writes had stopped, we had three different database engines to deal with.

### MySQL

The final SQL dump of all 11 databases came to just 523,250 bytes. At that size a full export and import was quick enough that setting up replication to shave a few seconds off the cutover made little sense. I’ve omitted the connection options here and substituted two example database names for the actual list.

```bash
mysqldump --single-transaction --routines --triggers --events \
  --hex-blob --default-character-set=utf8mb4 \
  --databases app_a app_b > final.sql
```

`--single-transaction` gives you a consistent read of InnoDB tables. It has no say over the SQLite files, let alone an upload in progress under the web root. Each backup could restore cleanly on its own and you could still end up with a release in the database whose installer hadn’t finished uploading when you copied the files. That’s why I kept a window with writes disabled.

After the import, we compared row counts across 55 tables. We checked accounts and grants separately and kept the MySQL root account created by the new panel. Opening a database as an administrator from the command line doesn’t tell you whether PHP can connect with the site’s usual account. We also requested the guestbook and admin pages that actually read from the database. Matching counts tell us the tables had the same number of rows. We didn’t compare every field in every row.

### SQLite and H2

DSH Insights, the LMWiki admin backend and another PHP site each had a SQLite database. During the rehearsal, while the old apps were running, we took logical snapshots using read transactions on read-only connections and Python’s `iterdump()`. At cutover the applications had exited, so we could copy the files cold.

With SQLite in WAL mode, committed transactions can still be in the `-wal` file, waiting to be written back to the main database. Copy only the `.db` file and you might get a database that opens fine but is missing recent records. We checked that no process on the old server still had the databases open, then collected the main files and any remaining `-wal` and `-shm` files. On the new server we stopped the services from the rehearsal before replacing their data.

We ran `PRAGMA integrity_check;` on all three restored databases. Each returned `ok`. Then we compared row counts for 21 application tables with the old server. The first check tests the structure of the database. You could restore yesterday’s backup by mistake and still get a perfectly good `ok`.

NFD uses embedded H2. We stopped the Java process, copied the database cold and compared the SHA-256 hashes on the two machines before starting the service. Afterwards we checked that the application could connect. The order matters here because reopening the database could cause the app to write to it again.

## The ten DNS records

At 20:21:52, the sites we were moving started returning `503` in Hong Kong. On the final pass, rsync scanned 10,538 entries under the web root and updated just two files. By 20:23:04 the services in Seoul were up and had passed the pre-cutover checks.

That’s when I started looking into whether I could change the Cloudflare records in one go.

I changed three records at Alibaba Cloud by hand. The other seven belonged to the same Cloudflare zone. One was DNS-only and six were proxied. There were 25 records in that zone, and some sites had to stay in Hong Kong. Replacing every occurrence of the old IP would have moved those as well.

I had TRAE fetch the full zone, pick out the seven records by hostname and type, check their old values, proxy settings and TTLs, and save a snapshot. Each patch in the batch request contained just the record ID and the new `content`. We fetched the zone again afterwards. All seven addresses had changed, proxy settings and TTLs were untouched, and the other 18 records still matched the snapshot.

Cloudflare accepted the changes at 20:39:02, exactly 17 minutes and 10 seconds after maintenance started. Stopping writes, syncing and bringing the services back up took 72 seconds. The next 15 minutes and 58 seconds went into waiting for and handling the DNS switch. I was still working through the dashboard and setting up API access during that window. Next time I’ll do all of that while the old sites are live, including taking the rollback snapshot. Once writes stop, I’ll only have to recheck the old values and submit the changes.

DNS caching added a separate delay. I hadn’t lowered the TTLs in advance. Right after the switch, one public resolver returned the new address for LMWiki’s update hostname while another still had the old one. The old server continued to reject writes. When we checked again at 20:47, both resolvers returned the new address for all four direct hostnames. Those timestamps can’t tell me exactly how long each visitor saw the maintenance page.

For the proxied hostnames, public DNS kept returning Cloudflare edge addresses. That tells you nothing about whether the origin changed. We sent requests with a marker and looked for the corresponding entries in the new server’s access logs to verify that those requests reached Seoul.

## Nine sites online and an empty control panel

After the switch I opened BaoTa and found the site list empty. The directories were all there in the file manager. The public sites worked.

We’d loaded the virtual host configs straight into Nginx, bypassing the panel’s site creation workflow. BaoTa tracks sites and their associated domains in SQLite. That’s what it queries to populate the list. Both tables were empty on the new machine.

Recreating the sites through the panel could have replaced our freshly tested proxy and rewrite rules with default templates. We backed up the panel database and all the virtual host configs, stopped the panel and added nine sites and ten hostnames in a single transaction. The first insert hit a column name that was also an SQL keyword. The transaction never committed, leaving both tables empty. Quoting the column name fixed the second attempt. The sites showed up again, and the hashes of all 15 Nginx config files matched their originals.

That fixed the list. I’ll still back up the live configs before changing PHP versions or rewrite rules in the panel. The panel knows what the sites are called now, but those few rows of metadata can’t reconstruct every rule already in place.

We had a similar issue with certificates. Four certificates managed by the old panel came over with the files. HTTPS worked on the day of the move, but the new panel had no renewal records for them. Once DNS pointed to Seoul, TRAE used the separate Certbot environment to complete webroot validation and issue fresh certificates for those four domains. We updated the paths in Nginx and reloaded it. All six certificates, including the two Certbot already managed, passed `certbot renew --dry-run`. We’ll have to wait until the next renewal is due to confirm the scheduled job works in production.

## Keeping Hong Kong around

I’ve left at least 72 hours for a rollback. The sites we moved are still write-disabled in Hong Kong. The projects we left there are running as usual.

If I pointed DNS back to Hong Kong now, the old dashboard wouldn’t show any analytics received in Seoul since the switch. Our rollback plan starts with stopping writes in Seoul and taking fresh database dumps and snapshots. We’d stage changed files in Hong Kong, check the available space and restore only the data belonging to the sites we moved. The projects still running in Hong Kong could have new data of their own by then. Copying an entire directory back over them would be risky. DNS would go back only after we’d tested the old server. We prepared scripts and backups for this but didn’t need to roll back tonight.

I still have to verify the archive on my NAS. The archive directory on the old machine contains 44 bind mounts. You can browse websites, old projects and backups in there, but many of those entries are just another view of directories elsewhere on the same machine. I need to check each mount source against the NAS to make sure there’s an independent copy, particularly of the old Docker volumes and historical backups that didn’t move with the sites.

Once I’ve checked those files, I can schedule the retirement of the Hong Kong server.
