import java.io.*; import java.nio.file.*;
public class Main { public static void main(String[] a) throws Exception {
  if (a.length<2 || !a[0].equals("--installClient")) System.exit(1);
  Path d=Paths.get(a[1],"versions","neoforge-21.1.200"); Files.createDirectories(d);
  Files.write(d.resolve("neoforge-21.1.200.json"),"{}".getBytes()); } }
