// Copyright matttrach 2026

package ts_ast

import (
	"crypto/sha1" //nolint:gosec // the kind's photo IDs are SHA-1 digests; the spec checks them
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/matttrach/terraform-provider-arch/internal/ir"
)

// emptySHA256 is the SHA-256 of an empty payload, which a GET request signs.
const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// s3GetAuthorization signs an S3 GetObject request (Signature Version 4, with the headers the
// aws_s3_image_metadata adapter sends) and returns its Authorization header. It gives the
// generated spec a known answer computed apart from the code it tests.
func s3GetAuthorization(creds presignCredentials, host, path string, now time.Time) string {
	return s3Authorization(creds, "GET", host, path, emptySHA256, nil, now)
}

// s3Authorization signs an S3 request (Signature Version 4) whose payload has the SHA-256
// payloadHash, with the host, x-amz-content-sha256, x-amz-date and x-amz-security-token headers
// and the extra ones (lowercase names), and returns its Authorization header.
func s3Authorization(creds presignCredentials, method, host, path, payloadHash string, extra map[string]string, now time.Time) string {
	amzDate := now.UTC().Format("20060102T150405Z")
	day := amzDate[:8]
	headers := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if creds.SessionToken != "" {
		headers["x-amz-security-token"] = creds.SessionToken
	}
	for name, value := range extra {
		headers[name] = value
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + headers[name] + "\n")
	}
	signedHeaders := strings.Join(names, ";")
	canonical := strings.Join([]string{method, path, "", canonicalHeaders.String(), signedHeaders, payloadHash}, "\n")
	scope := day + "/" + creds.Region + "/s3/aws4_request"
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, sha256Hex(canonical)}, "\n")
	key := hmacSHA256([]byte("AWS4"+creds.SecretAccessKey), day)
	for _, part := range []string{creds.Region, "s3", "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	return "AWS4-HMAC-SHA256 Credential=" + creds.AccessKeyID + "/" + scope + ", SignedHeaders=" + signedHeaders +
		", Signature=" + hex.EncodeToString(hmacSHA256(key, stringToSign))
}

// photoID is the first 12 hex digits of the SHA-1 of key, as the adapter computes it.
func photoID(key string) string {
	sum := sha1.Sum([]byte(key)) //nolint:gosec // an ID, not a security measure
	return hex.EncodeToString(sum[:])[:12]
}

func s3ImageMetadataClass(adapter ir.Adapter, base string, config, _ map[string]string) string {
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$BASE", base,
		"$TYPE", adapter.Type,
		"$PORT", adapter.Domain+"."+adapter.Port,
		"$FALLBACK", jsonString(config["fallback_slug"]),
	).Replace(s3ImageMetadataClassTS)
}

const (
	s3MetadataSpecBucket = "originals-test"
	s3MetadataSpecKey    = "uploads/1733356800000-Horned Lark, TX (1).jpg"
	s3MetadataSpecPath   = "/uploads/1733356800000-Horned%20Lark%2C%20TX%20%281%29.jpg"
)

func s3ImageMetadataSpec(adapter ir.Adapter, config, _ map[string]string) string {
	host := s3MetadataSpecBucket + ".s3." + presignSpecCreds.Region + ".amazonaws.com"
	want := s3GetAuthorization(presignSpecCreds, host, s3MetadataSpecPath, presignSpecNow)
	return strings.NewReplacer(
		"$NAME", adapter.Name,
		"$NOW", jsonString(presignSpecNow.Format("2006-01-02T15:04:05.000Z")),
		"$AMZ_DATE", jsonString(presignSpecNow.Format("20060102T150405Z")),
		"$REGION", jsonString(presignSpecCreds.Region),
		"$ACCESS_KEY_ID", jsonString(presignSpecCreds.AccessKeyID),
		"$SECRET_ACCESS_KEY", jsonString(presignSpecCreds.SecretAccessKey),
		"$SESSION_TOKEN", jsonString(presignSpecCreds.SessionToken),
		"$AUTHORIZATION", jsonString(want),
		"$BUCKET", jsonString(s3MetadataSpecBucket),
		"$URL", jsonString("https://"+host+s3MetadataSpecPath),
		"$PATH", jsonString(s3MetadataSpecPath),
		"$KEY", jsonString(s3MetadataSpecKey),
		"$PHOTO_ID", jsonString(photoID(s3MetadataSpecKey)),
		"$FALLBACK", jsonString(config["fallback_slug"]),
	).Replace(s3ImageMetadataSpecTS)
}

// s3ImageMetadataClassTS is the aws_s3_image_metadata adapter. Its placeholders are identifiers
// and a JSON string literal, which the kind's settings checks guarantee.
const s3ImageMetadataClassTS = `/**
 * $NAME is the $TYPE adapter for $PORT, of the aws_s3_image_metadata kind. It reads the IPTC, XMP
 * and EXIF metadata of JPEG photos in S3. It gets each photo with fetch, signed with the AWS
 * credentials and region of the environment (AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY,
 * AWS_SESSION_TOKEN and AWS_REGION, which AWS Lambda sets, or the container credentials endpoint,
 * which CodeBuild and ECS set); AWS_ENDPOINT_URL_S3 overrides the endpoint, with path-style URLs.
 */
export class $NAME extends $BASE {
    readonly #env: Readonly<Record<string, string | undefined>>;
    readonly #fetch: typeof fetch;
    readonly #now: () => Date;

    constructor(
        env: Readonly<Record<string, string | undefined>> = process.env,
        fetchFn: typeof fetch = fetch,
        now: () => Date = () => new Date(),
    ) {
        super();
        this.#env = env;
        this.#fetch = fetchFn;
        this.#now = now;
    }

    /**
     * describe gets the photo at key in bucket and resolves to its metadata: photo_id, source_key,
     * title, description, species, species_slug, keywords (a JSON array), taken_at and, when the
     * photo has them, camera, lens, width and height. Missing metadata gets fallbacks.
     */
    override async describe(bucket: string, key: string): Promise<Record<string, string>> {
        const found = $NAME.#readJpegMetadata(await this.#get(bucket, key));
        const title = found.title ?? $NAME.#titleFromKey(key);
        const species = found.keywords[0] ?? title;
        const slug = species.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
        const record: Record<string, string> = {
            photo_id: createHash("sha1").update(key).digest("hex").slice(0, 12),
            source_key: key,
            title,
            description: found.description ?? "Photograph of " + title,
            species,
            species_slug: slug === "" ? $FALLBACK : slug,
            keywords: JSON.stringify([...new Set([species, ...found.keywords])]),
            taken_at: found.takenAt ?? this.#now().toISOString(),
        };
        if (found.camera !== undefined) {
            record["camera"] = found.camera;
        }
        if (found.lens !== undefined) {
            record["lens"] = found.lens;
        }
        if (found.width !== undefined && found.height !== undefined) {
            record["width"] = String(found.width);
            record["height"] = String(found.height);
        }
        return record;
    }

    /** get resolves to the bytes of the object at key in bucket, with a signed GetObject request. */
    async #get(bucket: string, key: string): Promise<Uint8Array> {
        const region = this.#require("AWS_REGION");
        const { accessKeyId, secretAccessKey, sessionToken } = await this.#credentials();
        const endpoint = this.#env["AWS_ENDPOINT_URL_S3"];
        const path = "/" + key.split("/").map((part) => encodeURIComponent(part).replace(/[!'()*]/g, (c) => "%" + c.charCodeAt(0).toString(16).toUpperCase())).join("/");
        const url = endpoint !== undefined && endpoint !== ""
            ? new URL(endpoint.replace(/\/+$/, "") + "/" + bucket + path)
            : new URL("https://" + bucket + ".s3." + region + ".amazonaws.com" + path);
        const payloadHash = createHash("sha256").update("").digest("hex");
        const amzDate = this.#now().toISOString().slice(0, 19).replace(/[-:]/g, "") + "Z";
        const day = amzDate.slice(0, 8);
        const headers: Record<string, string> = {
            host: url.host,
            "x-amz-content-sha256": payloadHash,
            "x-amz-date": amzDate,
        };
        if (sessionToken !== undefined && sessionToken !== "") {
            headers["x-amz-security-token"] = sessionToken;
        }
        const names = Object.keys(headers).sort();
        const signedHeaders = names.join(";");
        const canonicalHeaders = names.map((name) => name + ":" + headers[name] + "\n").join("");
        const canonical = ["GET", url.pathname, "", canonicalHeaders, signedHeaders, payloadHash].join("\n");
        const scope = day + "/" + region + "/s3/aws4_request";
        const stringToSign = ["AWS4-HMAC-SHA256", amzDate, scope, createHash("sha256").update(canonical).digest("hex")].join("\n");
        let signingKey = createHmac("sha256", "AWS4" + secretAccessKey).update(day).digest();
        for (const part of [region, "s3", "aws4_request"]) {
            signingKey = createHmac("sha256", signingKey).update(part).digest();
        }
        const signature = createHmac("sha256", signingKey).update(stringToSign).digest("hex");
        const sent: Record<string, string> = { ...headers };
        delete sent["host"];
        sent["authorization"] = "AWS4-HMAC-SHA256 Credential=" + accessKeyId + "/" + scope + ", SignedHeaders=" + signedHeaders + ", Signature=" + signature;
        const response = await this.#fetch(url, { method: "GET", headers: sent });
        if (!response.ok) {
            throw new Error("$NAME: S3 GetObject of " + key + " failed with " + response.status + ": " + await response.text());
        }
        return new Uint8Array(await response.arrayBuffer());
    }
` + awsCredentialsTS + `
    #require(variable: string): string {
        const value = this.#env[variable];
        if (value === undefined || value === "") {
            throw new Error("$NAME: the environment variable " + variable + " is not set");
        }
        return value;
    }

    /**
     * readJpegMetadata reads the IPTC (Photoshop APP13), XMP and EXIF (APP1) metadata and the size
     * (SOF) of a JPEG. Values are tried in order: IPTC, then XMP, then EXIF. It reads up to the first
     * malformed part and keeps what it found before; a file that isn't a JPEG has no metadata.
     */
    static #readJpegMetadata(bytes: Uint8Array): {
        title: string | undefined;
        description: string | undefined;
        keywords: string[];
        takenAt: string | undefined;
        camera: string | undefined;
        lens: string | undefined;
        width: number | undefined;
        height: number | undefined;
    } {
        const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
        const iptc = new Map<number, string[]>();
        const exif = new Map<number, string>();
        let xmp = "";
        let width: number | undefined = undefined;
        let height: number | undefined = undefined;
        const xmpNamespace = "http://ns.adobe.com/xap/1.0/\0";
        try {
            if (bytes.byteLength >= 4 && view.getUint16(0) === 0xffd8) {
                let at = 2;
                while (at + 4 <= bytes.byteLength && view.getUint8(at) === 0xff) {
                    const marker = view.getUint8(at + 1);
                    if (marker === 0xff) {
                        at++;
                        continue;
                    }
                    if (marker === 0xd9 || marker === 0xda) {
                        break;
                    }
                    if (marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) {
                        at += 2;
                        continue;
                    }
                    const length = view.getUint16(at + 2);
                    if (length < 2) {
                        break;
                    }
                    const start = at + 4;
                    const end = Math.min(at + 2 + length, bytes.byteLength);
                    if (marker === 0xe1 && $NAME.#latin1(bytes, start, 6) === "Exif\0\0") {
                        $NAME.#readTiff(bytes, view, start + 6, exif);
                    } else if (marker === 0xe1 && $NAME.#latin1(bytes, start, xmpNamespace.length) === xmpNamespace) {
                        xmp = $NAME.#utf8(bytes, start + xmpNamespace.length, end);
                    } else if (marker === 0xed && $NAME.#latin1(bytes, start, 14) === "Photoshop 3.0\0") {
                        $NAME.#readPhotoshop(bytes, view, start + 14, end, iptc);
                    } else if (marker >= 0xc0 && marker <= 0xcf && marker !== 0xc4 && marker !== 0xc8 && marker !== 0xcc) {
                        height = view.getUint16(start + 1);
                        width = view.getUint16(start + 3);
                    }
                    at += 2 + length;
                }
            }
        } catch {
            // Malformed metadata: keep what was read before it.
        }
        const keywords = $NAME.#nonEmpty(iptc.get(25) ?? []);
        const make = $NAME.#clean(exif.get(0x010f));
        const model = $NAME.#clean(exif.get(0x0110));
        const taken = /^(\d{4}):(\d{2}):(\d{2})[ T](\d{2}):(\d{2}):(\d{2})/.exec(exif.get(0x9003) ?? "");
        return {
            title: $NAME.#clean(iptc.get(5)?.[0]) ?? $NAME.#xmpText(xmp, "dc:title") ?? $NAME.#clean(exif.get(0x010e)),
            description: $NAME.#clean(iptc.get(120)?.[0]) ?? $NAME.#xmpText(xmp, "dc:description"),
            keywords: keywords.length > 0 ? keywords : $NAME.#xmpList(xmp, "dc:subject"),
            takenAt: taken === null ? undefined : taken[1] + "-" + taken[2] + "-" + taken[3] + "T" + taken[4] + ":" + taken[5] + ":" + taken[6],
            camera: model !== undefined && make !== undefined && !model.startsWith(make) ? make + " " + model : model ?? make,
            lens: $NAME.#clean(exif.get(0xa434)),
            width,
            height,
        };
    }

    /** readTiff reads the ASCII tags the adapter uses from IFD0 and its Exif IFD of the TIFF at start. */
    static #readTiff(bytes: Uint8Array, view: DataView, start: number, exif: Map<number, string>): void {
        const little = $NAME.#latin1(bytes, start, 2) === "II";
        const wanted = [0x010e, 0x010f, 0x0110, 0x9003, 0xa434];
        const readIfd = (offset: number, top: boolean): void => {
            const count = view.getUint16(start + offset, little);
            for (let n = 0; n < count; n++) {
                const entry = start + offset + 2 + n * 12;
                const tag = view.getUint16(entry, little);
                const type = view.getUint16(entry + 2, little);
                const length = view.getUint32(entry + 4, little);
                if (top && tag === 0x8769 && type === 4) {
                    readIfd(view.getUint32(entry + 8, little), false);
                } else if (type === 2 && wanted.includes(tag)) {
                    const at = length <= 4 ? entry + 8 : start + view.getUint32(entry + 8, little);
                    exif.set(tag, $NAME.#utf8(bytes, at, at + length).replace(/\0[\s\S]*$/, ""));
                }
            }
        };
        readIfd(view.getUint32(start + 4, little), true);
    }

    /** readPhotoshop reads the IPTC datasets of record 2 from the Photoshop image resources. */
    static #readPhotoshop(bytes: Uint8Array, view: DataView, start: number, end: number, iptc: Map<number, string[]>): void {
        let at = start;
        while (at + 12 <= end && $NAME.#latin1(bytes, at, 4) === "8BIM") {
            const id = view.getUint16(at + 4);
            const nameLength = view.getUint8(at + 6);
            let data = at + 7 + nameLength + ((1 + nameLength) % 2);
            const size = view.getUint32(data);
            data += 4;
            if (id === 0x0404) {
                let p = data;
                const iimEnd = Math.min(data + size, end);
                while (p + 5 <= iimEnd && view.getUint8(p) === 0x1c) {
                    const record = view.getUint8(p + 1);
                    const dataset = view.getUint8(p + 2);
                    let length = view.getUint16(p + 3);
                    p += 5;
                    if ((length & 0x8000) !== 0) {
                        const n = length & 0x7fff;
                        length = 0;
                        for (let k = 0; k < n; k++) {
                            length = length * 256 + view.getUint8(p + k);
                        }
                        p += n;
                    }
                    if (record === 2) {
                        iptc.set(dataset, [...(iptc.get(dataset) ?? []), $NAME.#utf8(bytes, p, p + length)]);
                    }
                    p += length;
                }
            }
            at = data + size + (size % 2);
        }
    }

    /** xmpText reads the first value of an XMP property, such as a dc:title language alternative. */
    static #xmpText(xmp: string, name: string): string | undefined {
        const block = new RegExp("<" + name + "\\b[^>]*>([\\s\\S]*?)</" + name + ">").exec(xmp)?.[1];
        if (block === undefined) {
            return $NAME.#clean($NAME.#unescapeXml(new RegExp("\\s" + name + "=\"([^\"]*)\"").exec(xmp)?.[1]));
        }
        return $NAME.#clean($NAME.#unescapeXml(/<rdf:li\b[^>]*>([\s\S]*?)<\/rdf:li>/.exec(block)?.[1] ?? block));
    }

    /** xmpList reads the values of an XMP list property, such as the dc:subject bag. */
    static #xmpList(xmp: string, name: string): string[] {
        const block = new RegExp("<" + name + "\\b[^>]*>([\\s\\S]*?)</" + name + ">").exec(xmp)?.[1] ?? "";
        return $NAME.#nonEmpty([...block.matchAll(/<rdf:li\b[^>]*>([\s\S]*?)<\/rdf:li>/g)].map((m) => $NAME.#unescapeXml(m[1]) ?? ""));
    }

    static #unescapeXml(s: string | undefined): string | undefined {
        const named: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: "\"", apos: "'" };
        return s?.replace(/&(#x[0-9a-fA-F]+|#[0-9]+|amp|lt|gt|quot|apos);/g, (_, e: string) =>
            named[e] ?? String.fromCodePoint(e.startsWith("#x") ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10)));
    }

    /** titleFromKey makes a title from a key's file name: "uploads/1733-horned_lark.jpg" is "Horned Lark". */
    static #titleFromKey(key: string): string {
        const file = key.slice(key.lastIndexOf("/") + 1);
        const dot = file.lastIndexOf(".");
        const stem = (dot > 0 ? file.slice(0, dot) : file).replace(/^\d+[-_]/, "");
        const words = stem.replace(/[-_]+/g, " ").split(/\s+/).filter((w) => w !== "");
        const title = words.map((w) => w.charAt(0).toUpperCase() + w.slice(1).toLowerCase()).join(" ");
        return title === "" ? "Untitled" : title;
    }

    static #clean(s: string | undefined): string | undefined {
        const trimmed = s?.trim();
        return trimmed === undefined || trimmed === "" ? undefined : trimmed;
    }

    static #nonEmpty(values: string[]): string[] {
        return values.map((v) => v.trim()).filter((v) => v !== "");
    }

    static #latin1(bytes: Uint8Array, start: number, length: number): string {
        return String.fromCharCode(...bytes.subarray(start, start + length));
    }

    static #utf8(bytes: Uint8Array, start: number, end: number): string {
        if (end > bytes.byteLength) {
            throw new RangeError("metadata runs past the end of the file");
        }
        return new TextDecoder().decode(bytes.subarray(start, end));
    }
}
`

// s3ImageMetadataSpecTS checks the adapter against a fake fetch that serves JPEGs it builds, and
// its signature against one computed in Go for the same request.
const s3ImageMetadataSpecTS = `describe("$NAME", () => {
    const env = {
        AWS_REGION: $REGION,
        AWS_ACCESS_KEY_ID: $ACCESS_KEY_ID,
        AWS_SECRET_ACCESS_KEY: $SECRET_ACCESS_KEY,
        AWS_SESSION_TOKEN: $SESSION_TOKEN,
    };
    const now = () => new Date($NOW);
    const encoder = new TextEncoder();

    function u16(n: number): number[] {
        return [(n >> 8) & 255, n & 255];
    }
    function u32(n: number): number[] {
        return [...u16(Math.floor(n / 65536)), ...u16(n % 65536)];
    }
    function text(s: string): number[] {
        return [...encoder.encode(s)];
    }
    function segment(marker: number, payload: number[]): number[] {
        return [0xff, marker, ...u16(payload.length + 2), ...payload];
    }
    // exif is an APP1 segment with a big-endian TIFF of ASCII tags: IFD0, which points to an Exif IFD.
    function exif(ifd0: [number, string][], exifIfd: [number, string][]): number[] {
        const exifAt = 8 + 2 + (ifd0.length + 1) * 12 + 4;
        const dataAt = exifAt + 2 + exifIfd.length * 12 + 4;
        const data: number[] = [];
        const entry = ([tag, value]: [number, string]): number[] => {
            const bytes = [...text(value), 0];
            const count = bytes.length;
            if (count <= 4) {
                while (bytes.length < 4) {
                    bytes.push(0);
                }
                return [...u16(tag), ...u16(2), ...u32(count), ...bytes];
            }
            const at = dataAt + data.length;
            data.push(...bytes);
            return [...u16(tag), ...u16(2), ...u32(count), ...u32(at)];
        };
        const first = [...u16(ifd0.length + 1), ...ifd0.flatMap(entry), ...u16(0x8769), ...u16(4), ...u32(1), ...u32(exifAt), ...u32(0)];
        const second = [...u16(exifIfd.length), ...exifIfd.flatMap(entry), ...u32(0)];
        return segment(0xe1, [...text("Exif"), 0, 0, 0x4d, 0x4d, 0, 42, ...u32(8), ...first, ...second, ...data]);
    }
    // iptc is an APP13 segment with the IPTC datasets of record 2 in a Photoshop image resource.
    function iptc(datasets: [number, string][]): number[] {
        const iim = datasets.flatMap(([dataset, value]) => [0x1c, 2, dataset, ...u16(text(value).length), ...text(value)]);
        const padding = iim.length % 2 === 1 ? [0] : [];
        return segment(0xed, [...text("Photoshop 3.0"), 0, ...text("8BIM"), ...u16(0x0404), 0, 0, ...u32(iim.length), ...iim, ...padding]);
    }
    function xmp(xml: string): number[] {
        return segment(0xe1, [...text("http://ns.adobe.com/xap/1.0/"), 0, ...text(xml)]);
    }
    function sof(width: number, height: number): number[] {
        return segment(0xc0, [8, ...u16(height), ...u16(width), 1, 1, 0x11, 0]);
    }
    function jpeg(...segments: number[][]): Uint8Array<ArrayBuffer> {
        return new Uint8Array([0xff, 0xd8, ...segments.flat(), 0xff, 0xd9]);
    }

    interface Call {
        url: string;
        method: string;
        headers: Record<string, string>;
    }

    // fake returns a fetch that records each request and responds with body, or with status.
    function fake(body: Uint8Array<ArrayBuffer>, status = 200): { fetchFn: typeof fetch; calls: Call[] } {
        const calls: Call[] = [];
        const fetchFn = (async (url: string | URL | Request, init?: RequestInit) => {
            calls.push({ url: String(url), method: String(init?.method), headers: (init?.headers ?? {}) as Record<string, string> });
            return status === 200 ? new Response(body) : new Response("<Error><Code>AccessDenied</Code></Error>", { status });
        }) as typeof fetch;
        return { fetchFn, calls };
    }

    // rejection resolves to the message promise rejects with.
    async function rejection(promise: Promise<unknown>): Promise<string> {
        try {
            await promise;
        } catch (error) {
            return error instanceof Error ? error.message : String(error);
        }
        throw new Error("expected a rejection");
    }

    function expectRecord(got: Record<string, string>, want: Record<string, string>): void {
        if (JSON.stringify(got) !== JSON.stringify(want)) {
            throw new Error("unexpected record " + JSON.stringify(got) + ", want " + JSON.stringify(want));
        }
    }

    const full = jpeg(
        exif([[0x010e, "EXIF description"], [0x010f, "Canon"], [0x0110, "Canon EOS R5"]], [[0x9003, "2024:05:01 07:15:00"], [0xa434, "RF100-500mm F4.5-7.1 L IS USM"]]),
        xmp("<x:xmpmeta><rdf:RDF><rdf:Description><dc:title><rdf:Alt><rdf:li xml:lang=\"x-default\">XMP title</rdf:li></rdf:Alt></dc:title></rdf:Description></rdf:RDF></x:xmpmeta>"),
        iptc([[5, "Horned Lark in Texas"], [120, "A horned lark on a fence post."], [25, "Horned Lark"], [25, " lark "], [25, "Horned Lark"]]),
        sof(6000, 4000),
    );

    it("describe signs a GetObject request", async () => {
        const { fetchFn, calls } = fake(full);
        await new $NAME(env, fetchFn, now).describe($BUCKET, $KEY);
        const call = calls[0];
        if (calls.length !== 1 || call === undefined) {
            throw new Error("expected one request, got " + calls.length);
        }
        if (call.url !== $URL || call.method !== "GET") {
            throw new Error("unexpected request " + call.method + " " + call.url);
        }
        const want: Record<string, string> = {
            "x-amz-content-sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
            "x-amz-date": $AMZ_DATE,
            "x-amz-security-token": $SESSION_TOKEN,
            authorization: $AUTHORIZATION,
        };
        for (const [name, value] of Object.entries(want)) {
            if (call.headers[name] !== value) {
                throw new Error("unexpected " + name + " header " + call.headers[name] + ", want " + value);
            }
        }
    });

    it("describe reads IPTC before XMP and EXIF", async () => {
        const { fetchFn } = fake(full);
        expectRecord(await new $NAME(env, fetchFn, now).describe($BUCKET, $KEY), {
            photo_id: $PHOTO_ID,
            source_key: $KEY,
            title: "Horned Lark in Texas",
            description: "A horned lark on a fence post.",
            species: "Horned Lark",
            species_slug: "horned-lark",
            keywords: JSON.stringify(["Horned Lark", "lark"]),
            taken_at: "2024-05-01T07:15:00",
            camera: "Canon EOS R5",
            lens: "RF100-500mm F4.5-7.1 L IS USM",
            width: "6000",
            height: "4000",
        });
    });

    it("describe falls back to XMP", async () => {
        const photo = jpeg(xmp(
            "<x:xmpmeta><rdf:RDF><rdf:Description>" +
            "<dc:title><rdf:Alt><rdf:li xml:lang=\"x-default\">Snowy Egret &amp; Friend</rdf:li></rdf:Alt></dc:title>" +
            "<dc:description><rdf:Alt><rdf:li xml:lang=\"x-default\">Wading at dawn</rdf:li></rdf:Alt></dc:description>" +
            "<dc:subject><rdf:Bag><rdf:li>Snowy Egret</rdf:li><rdf:li>egret</rdf:li></rdf:Bag></dc:subject>" +
            "</rdf:Description></rdf:RDF></x:xmpmeta>"));
        const { fetchFn } = fake(photo);
        const record = await new $NAME(env, fetchFn, now).describe($BUCKET, $KEY);
        expectRecord({ title: record["title"] ?? "", description: record["description"] ?? "", species: record["species"] ?? "", keywords: record["keywords"] ?? "" }, {
            title: "Snowy Egret & Friend",
            description: "Wading at dawn",
            species: "Snowy Egret",
            keywords: JSON.stringify(["Snowy Egret", "egret"]),
        });
    });

    it("describe falls back to the EXIF description, then the title", async () => {
        const { fetchFn } = fake(jpeg(exif([[0x010e, "Great Blue Heron"]], [])));
        const record = await new $NAME(env, fetchFn, now).describe($BUCKET, $KEY);
        expectRecord(record, {
            photo_id: $PHOTO_ID,
            source_key: $KEY,
            title: "Great Blue Heron",
            description: "Photograph of Great Blue Heron",
            species: "Great Blue Heron",
            species_slug: "great-blue-heron",
            keywords: JSON.stringify(["Great Blue Heron"]),
            taken_at: $NOW,
        });
    });

    it("describe makes a title from the file name of a file without metadata", async () => {
        const { fetchFn } = fake(encoder.encode("not a JPEG"));
        const record = await new $NAME(env, fetchFn, now).describe($BUCKET, "uploads/1733356800000-snowy_EGRET.jpeg");
        if (record["title"] !== "Snowy Egret" || record["species_slug"] !== "snowy-egret" || record["camera"] !== undefined || record["width"] !== undefined) {
            throw new Error("unexpected record " + JSON.stringify(record));
        }
    });

    it("describe keeps what it read before malformed metadata", async () => {
        const photo = jpeg(iptc([[5, "Killdeer"]]), [0xff, 0xe1, 0x7f, 0xff, 0x45]);
        const { fetchFn } = fake(photo);
        const record = await new $NAME(env, fetchFn, now).describe($BUCKET, $KEY);
        if (record["title"] !== "Killdeer") {
            throw new Error("unexpected record " + JSON.stringify(record));
        }
    });

    it("describe uses the fallback slug for a species without a-z or 0-9", async () => {
        const { fetchFn } = fake(jpeg(iptc([[25, "鳥"]])));
        const record = await new $NAME(env, fetchFn, now).describe($BUCKET, $KEY);
        if (record["species"] !== "鳥" || record["species_slug"] !== $FALLBACK) {
            throw new Error("unexpected record " + JSON.stringify(record));
        }
    });

    it("rejects when S3 responds with an error", async () => {
        const { fetchFn } = fake(full, 403);
        const message = await rejection(new $NAME(env, fetchFn, now).describe($BUCKET, $KEY));
        if (!message.startsWith("$NAME: S3 GetObject of " + $KEY + " failed with 403: ") || !message.includes("AccessDenied")) {
            throw new Error("unexpected rejection " + message);
        }
    });

    it("calls AWS_ENDPOINT_URL_S3 with a path-style URL when it is set", async () => {
        const { fetchFn, calls } = fake(full);
        await new $NAME({ ...env, AWS_ENDPOINT_URL_S3: "http://127.0.0.1:9000/" }, fetchFn, now).describe($BUCKET, $KEY);
        if (calls[0]?.url !== "http://127.0.0.1:9000/" + $BUCKET + $PATH) {
            throw new Error("unexpected URL " + calls[0]?.url);
        }
    });

    it("rejects when AWS_REGION is not set", async () => {
        const { AWS_REGION: _, ...unset } = env;
        const { fetchFn, calls } = fake(full);
        const message = await rejection(new $NAME(unset, fetchFn, now).describe($BUCKET, $KEY));
        if (message !== "$NAME: the environment variable AWS_REGION is not set" || calls.length !== 0) {
            throw new Error("unexpected rejection " + message);
        }
    });

    function operation(e: Readonly<Record<string, string | undefined>>, fetchFn: typeof fetch): () => Promise<unknown> {
        const adapter = new $NAME(e, fetchFn, now);
        return () => adapter.describe($BUCKET, $KEY);
    }
` + awsCredentialsSpecTS + `});
`
